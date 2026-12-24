//! The reliability layer inside the session manager, with a fake clock and fake connections.

use std::sync::atomic::{AtomicI64, Ordering};
use std::sync::{Arc, Mutex};

use crate::metrics::Collector;
use crate::protocol::{MessageType, Packet, Scenario, ACK_DELAY_MS, EVENT_ACK, FLAG_RELIABLE};
use crate::protocol::{RETRANSMIT_ATTEMPTS, RETRANSMIT_MS};
use crate::session::tests::FakeConn;
use crate::session::{Listener, Manager, MAX_SESSIONS};
use crate::transport::{Conn, Handler};

const START_NS: i64 = 1_000_000_000;
const NANOS_PER_MILLI: i64 = 1_000_000;
const FIGHTING_ID: u8 = 3;
const ECHO_ID: u8 = 1;
const OLD_SEQ_DISTANCE: u32 = 40;
const RELIABLE_PAYLOAD: [u8; 1] = [1];

#[derive(Default)]
pub(super) struct PayloadListener {
    pub(super) payloads: Mutex<Vec<Vec<u8>>>,
    pub(super) leaves: Mutex<Vec<u32>>,
}

impl Listener for PayloadListener {
    fn on_join(&self, _player: u32) {}

    fn on_packet(&self, _player: u32, packet: Packet, _recv_at: i64) {
        self.payloads.lock().unwrap().push(packet.payload);
    }

    fn on_leave(&self, player: u32) {
        self.leaves.lock().unwrap().push(player);
    }
}

pub(super) struct Scene {
    pub(super) manager: Manager,
    pub(super) collector: Arc<Collector>,
    pub(super) clock: Arc<AtomicI64>,
    pub(super) listener: Arc<PayloadListener>,
}

impl Scene {
    pub(super) fn new(scenario: Scenario) -> Scene {
        let collector = Arc::new(Collector::new("rust", "fighting"));
        let clock = Arc::new(AtomicI64::new(START_NS));
        let mut manager = Manager::with_limit(scenario, collector.clone(), MAX_SESSIONS);
        let clock_reader = clock.clone();
        manager.clock = Box::new(move || clock_reader.load(Ordering::Relaxed));
        let listener = Arc::new(PayloadListener::default());
        manager.set_listener(listener.clone());
        Scene { manager, collector, clock, listener }
    }

    pub(super) fn advance_ms(&self, millis: i64) {
        self.clock.fetch_add(millis * NANOS_PER_MILLI, Ordering::Relaxed);
    }

    pub(super) fn poll(&self) {
        self.manager.poll_reliable(&mut Vec::new());
    }

    /// Joins and returns the session ID. The welcome stays in the connection.
    pub(super) fn join(&self, conn: &Arc<FakeConn>, scenario_id: u8) -> u32 {
        let join = Packet::new(MessageType::Join, 1, vec![scenario_id]);
        self.deliver(conn, join);
        conn.sent_packets().last().expect("welcome").session
    }

    pub(super) fn deliver(&self, conn: &Arc<FakeConn>, packet: Packet) {
        let peer: Arc<dyn Conn> = conn.clone();
        self.manager.on_packet(&peer, &packet.encode().expect("encode"), 0);
    }
}

fn from_client(session: u32, seq: u32, flags: u8) -> Packet {
    let mut packet = Packet::new(MessageType::Event, 7, RELIABLE_PAYLOAD.to_vec());
    (packet.session, packet.seq, packet.flags) = (session, seq, flags);
    packet
}

fn ack_event(session: u32, payload: Vec<u8>) -> Packet {
    let mut packet = Packet::new(MessageType::Event, 7, payload);
    packet.session = session;
    packet
}

fn reliable_to_client() -> Packet {
    let mut packet = Packet::new(MessageType::Event, 0, vec![9]);
    packet.flags = FLAG_RELIABLE;
    packet
}

fn counters(scene: &Scene) -> (u64, u64, u64) {
    let line = scene.collector.flush();
    (line.packets_in, line.packets_out, line.errors)
}

struct Joined {
    scene: Scene,
    conn: Arc<FakeConn>,
    session: u32,
}

fn joined_fighting() -> Joined {
    let scene = Scene::new(Scenario::Fighting);
    let conn = FakeConn::new(6000);
    let session = scene.join(&conn, FIGHTING_ID);
    conn.take_packets();
    scene.collector.flush();
    Joined { scene, conn, session }
}

#[test]
fn a_reliable_send_is_resent_with_the_same_seq_and_counted() {
    let Joined { scene, conn, session } = joined_fighting();
    scene.manager.send(session, &reliable_to_client(), 0);
    let first = conn.take_packets().remove(0);
    scene.advance_ms(RETRANSMIT_MS);
    scene.poll();
    let resends = conn.take_packets();
    assert_eq!(resends.len(), 1);
    assert_eq!((resends[0].seq, resends[0].flags, &resends[0].payload), (first.seq, FLAG_RELIABLE, &first.payload));
    assert_eq!(counters(&scene).1, 2);
}

#[test]
fn an_ack_from_the_client_stops_the_resend() {
    let Joined { scene, conn, session } = joined_fighting();
    scene.manager.send(session, &reliable_to_client(), 0);
    let seq = conn.take_packets()[0].seq;
    let mut ack = from_client(session, 1, 0);
    ack.ack = seq;
    scene.deliver(&conn, ack);
    scene.advance_ms(RETRANSMIT_MS);
    scene.poll();
    assert!(conn.take_packets().is_empty());
}

#[test]
fn the_session_ends_after_the_resends_without_an_ack() {
    let Joined { scene, conn, session } = joined_fighting();
    scene.manager.send(session, &reliable_to_client(), 0);
    conn.take_packets();
    for round in 1..=RETRANSMIT_ATTEMPTS {
        scene.advance_ms(RETRANSMIT_MS);
        scene.poll();
        assert!(!conn.is_closed(), "still open at resend {round}");
    }
    assert_eq!(conn.take_packets().len(), RETRANSMIT_ATTEMPTS as usize);
    scene.advance_ms(RETRANSMIT_MS);
    scene.poll();
    let line = scene.collector.flush();
    assert_eq!((conn.is_closed(), line.disconnects, line.clients), (true, 1, 0));
    assert_eq!(*scene.listener.leaves.lock().unwrap(), vec![session]);
}

#[test]
fn a_duplicate_reaches_the_listener_once_and_counts_as_nothing() {
    let Joined { scene, conn, session } = joined_fighting();
    scene.deliver(&conn, from_client(session, 1, FLAG_RELIABLE));
    scene.deliver(&conn, from_client(session, 1, FLAG_RELIABLE));
    assert_eq!(scene.listener.payloads.lock().unwrap().len(), 1);
    assert_eq!(counters(&scene), (1, 0, 0));
}

#[test]
fn an_ack_event_is_sent_after_the_delay_and_carries_the_ack_fields() {
    let Joined { scene, conn, session } = joined_fighting();
    scene.deliver(&conn, from_client(session, 1, FLAG_RELIABLE));
    scene.deliver(&conn, from_client(session, 3, FLAG_RELIABLE));
    scene.poll();
    assert!(conn.take_packets().is_empty(), "the ack is not due yet");
    scene.advance_ms(ACK_DELAY_MS);
    scene.poll();
    let sent = conn.take_packets();
    assert_eq!(sent.len(), 1);
    let ack = &sent[0];
    assert_eq!((ack.msg_type, ack.flags, ack.payload.clone()), (MessageType::Event, 0, vec![EVENT_ACK]));
    assert_eq!((ack.ack, ack.ack_bits), (3, 0b10));
    scene.advance_ms(ACK_DELAY_MS);
    scene.poll();
    assert!(conn.take_packets().is_empty(), "one ack event for one ack");
}

#[test]
fn no_ack_event_is_sent_when_another_packet_carried_the_ack() {
    let Joined { scene, conn, session } = joined_fighting();
    scene.deliver(&conn, from_client(session, 1, FLAG_RELIABLE));
    scene.manager.send(session, &Packet::new(MessageType::Input, 0, vec![1]), 0);
    conn.take_packets();
    scene.advance_ms(ACK_DELAY_MS);
    scene.poll();
    assert!(conn.take_packets().is_empty());
}

#[test]
fn a_websocket_session_has_no_reliability_layer() {
    let scene = Scene::new(Scenario::Fighting);
    let conn = FakeConn::with_loss(6001, false);
    let session = scene.join(&conn, FIGHTING_ID);
    conn.take_packets();
    scene.manager.send(session, &reliable_to_client(), 0);
    scene.deliver(&conn, from_client(session, 5, FLAG_RELIABLE));
    scene.deliver(&conn, from_client(session, 5, FLAG_RELIABLE));
    scene.advance_ms(10 * RETRANSMIT_MS);
    scene.poll();
    let sent = conn.take_packets();
    assert_eq!(sent.len(), 1, "no resend and no ack event");
    assert_eq!((sent[0].ack, sent[0].ack_bits), (0, 0));
    assert_eq!(scene.listener.payloads.lock().unwrap().len(), 2, "no duplicate drop");
}

#[test]
fn an_echo_session_on_udp_keeps_the_ack_fields_at_zero() {
    let scene = Scene::new(Scenario::Echo);
    let conn = FakeConn::new(6002);
    let session = scene.join(&conn, ECHO_ID);
    let mut ping = Packet::new(MessageType::Ping, 3, vec![1, 2]);
    (ping.session, ping.seq) = (session, 9);
    scene.deliver(&conn, ping.clone());
    scene.deliver(&conn, ping);
    assert_eq!(scene.listener.payloads.lock().unwrap().len(), 2);
    scene.manager.send(session, &Packet::new(MessageType::Ping, 3, vec![1]), 0);
    let last = conn.take_packets().pop().expect("reply");
    assert_eq!((last.ack, last.ack_bits), (0, 0));
}

#[test]
fn a_late_resend_beyond_32_seqs_gets_an_explicit_ack() {
    let Joined { scene, conn, session } = joined_fighting();
    scene.deliver(&conn, from_client(session, 1, FLAG_RELIABLE));
    scene.deliver(&conn, from_client(session, 1 + OLD_SEQ_DISTANCE, 0));
    scene.deliver(&conn, from_client(session, 1, FLAG_RELIABLE));
    scene.poll();
    let explicit: Vec<Packet> = conn.take_packets().into_iter().filter(|packet| packet.payload.len() == 5).collect();
    assert_eq!(explicit.len(), 1);
    assert_eq!((explicit[0].msg_type, explicit[0].flags), (MessageType::Event, 0));
    assert_eq!(explicit[0].payload, vec![EVENT_ACK, 1, 0, 0, 0]);
}

#[test]
fn an_ack_event_with_a_seq_clears_that_packet_from_the_resend_queue() {
    let Joined { scene, conn, session } = joined_fighting();
    scene.manager.send(session, &reliable_to_client(), 0);
    let seq = conn.take_packets()[0].seq;
    let mut payload = vec![EVENT_ACK];
    payload.extend_from_slice(&seq.to_le_bytes());
    scene.deliver(&conn, ack_event(session, payload));
    scene.advance_ms(RETRANSMIT_MS);
    scene.poll();
    assert!(conn.take_packets().is_empty());
    assert!(scene.listener.payloads.lock().unwrap().is_empty(), "the game never sees an ack event");
    assert_eq!(counters(&scene).2, 0);
}

#[test]
fn an_ack_event_with_a_wrong_payload_length_counts_one_error() {
    let Joined { scene, conn, session } = joined_fighting();
    scene.deliver(&conn, ack_event(session, vec![EVENT_ACK, 1, 2]));
    scene.deliver(&conn, ack_event(session, vec![EVENT_ACK, 1, 2, 3, 4, 5]));
    assert_eq!(counters(&scene).2, 2);
    assert!(scene.listener.payloads.lock().unwrap().is_empty());
}

#[test]
fn an_ack_event_without_a_seq_is_valid_and_needs_no_welcome() {
    let Joined { scene, conn, session } = joined_fighting();
    scene.deliver(&conn, ack_event(session, vec![EVENT_ACK]));
    assert_eq!(counters(&scene), (1, 0, 0));
    assert!(scene.listener.payloads.lock().unwrap().is_empty());
}
