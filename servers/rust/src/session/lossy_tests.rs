//! AC4: with 5% loss in both directions every reliable message arrives exactly once.
//! One message each step is 100 packets each second in each direction. The ack_bits field covers
//! 32 packets, so a much higher rate would stop an ack for a packet that was lost twice.

use std::collections::HashMap;
use std::io;
use std::net::SocketAddr;
use std::sync::atomic::{AtomicI64, Ordering};
use std::sync::{Arc, Mutex};

use crate::metrics::Collector;
use crate::protocol::{self, MessageType, Packet, Scenario, Stamp, EVENT_ACK, EVENT_MATCH_START, FLAG_RELIABLE};
use crate::session::reliability::Reliability;
use crate::session::{Listener, Manager, MAX_SESSIONS};
use crate::transport::{Conn, Handler};

const LOSS_PERCENT: u32 = 5;
const PERCENT: u32 = 100;
const LOSS_SEED: u32 = 20_260_101;
const MESSAGES_PER_DIRECTION: u32 = 2000;
const STEP_MS: i64 = 10;
const MAX_STEPS: u32 = 4000;
const CLIENT_COUNT: u16 = 2;
const FIRST_PORT: u16 = 7000;
const FIGHTING_ID: u8 = 3;
const MESSAGE_PAYLOAD_BYTES: usize = 5;
const START_NS: i64 = 1_000_000_000;
const NANOS_PER_MILLI: i64 = 1_000_000;

/// A seeded xorshift32 source of loss decisions. Both directions share it.
struct LossyLink {
    state: u32,
    dropped: u32,
}

impl LossyLink {
    fn drops(&mut self) -> bool {
        self.state ^= self.state << 13;
        self.state ^= self.state >> 17;
        self.state ^= self.state << 5;
        let is_dropped = self.state % PERCENT < LOSS_PERCENT;
        self.dropped += u32::from(is_dropped);
        is_dropped
    }
}

/// The server's view of one client. A packet to the client can get lost.
struct LossyConn {
    remote: SocketAddr,
    link: Arc<Mutex<LossyLink>>,
    inbox: Mutex<Vec<Vec<u8>>>,
}

impl Conn for LossyConn {
    fn remote(&self) -> SocketAddr {
        self.remote
    }

    fn is_lossy(&self) -> bool {
        true
    }

    fn send(&self, data: Vec<u8>) -> io::Result<()> {
        if !self.link.lock().unwrap().drops() {
            self.inbox.lock().unwrap().push(data);
        }
        Ok(())
    }

    fn close(&self) {}
}

#[derive(Default)]
struct MessageCounter {
    received: Mutex<HashMap<u32, HashMap<u32, u32>>>,
}

fn message_index(packet: &Packet) -> Option<u32> {
    let is_message = packet.flags & FLAG_RELIABLE != 0
        && packet.payload.len() == MESSAGE_PAYLOAD_BYTES
        && packet.payload[0] == EVENT_MATCH_START;
    is_message.then(|| u32::from_le_bytes([packet.payload[1], packet.payload[2], packet.payload[3], packet.payload[4]]))
}

fn message_packet(index: u32) -> Packet {
    let mut payload = vec![EVENT_MATCH_START];
    payload.extend_from_slice(&index.to_le_bytes());
    let mut packet = Packet::new(MessageType::Event, 0, payload);
    packet.flags = FLAG_RELIABLE;
    packet
}

impl Listener for MessageCounter {
    fn on_join(&self, player: u32) {
        self.received.lock().unwrap().insert(player, HashMap::new());
    }

    fn on_packet(&self, player: u32, packet: Packet, _recv_at: i64) {
        let Some(index) = message_index(&packet) else {
            return;
        };
        *self.received.lock().unwrap().entry(player).or_default().entry(index).or_insert(0) += 1;
    }

    fn on_leave(&self, _player: u32) {}
}

struct LossyClient {
    conn: Arc<LossyConn>,
    state: Reliability,
    session: u32,
    received: HashMap<u32, u32>,
}

struct Scene {
    manager: Manager,
    clock: Arc<AtomicI64>,
    counter: Arc<MessageCounter>,
    link: Arc<Mutex<LossyLink>>,
    clients: Vec<LossyClient>,
}

impl Scene {
    fn new() -> Scene {
        let clock = Arc::new(AtomicI64::new(START_NS));
        let clock_reader = clock.clone();
        let collector = Arc::new(Collector::new("rust", "fighting"));
        let mut manager = Manager::with_limit(Scenario::Fighting, collector, MAX_SESSIONS);
        manager.clock = Box::new(move || clock_reader.load(Ordering::Relaxed));
        let counter = Arc::new(MessageCounter::default());
        manager.set_listener(counter.clone());
        let link = Arc::new(Mutex::new(LossyLink { state: LOSS_SEED, dropped: 0 }));
        let mut scene = Scene { manager, clock, counter, link, clients: Vec::new() };
        for number in 0..CLIENT_COUNT {
            scene.add_client(FIRST_PORT + number);
        }
        scene
    }

    fn now(&self) -> i64 {
        self.clock.load(Ordering::Relaxed)
    }

    fn add_client(&mut self, port: u16) {
        let remote: SocketAddr = format!("127.0.0.1:{port}").parse().unwrap();
        let conn = Arc::new(LossyConn { remote, link: self.link.clone(), inbox: Mutex::new(Vec::new()) });
        let peer: Arc<dyn Conn> = conn.clone();
        let join = Packet::new(MessageType::Join, 1, vec![FIGHTING_ID]).encode().unwrap();
        self.manager.on_packet(&peer, &join, 0);
        let session = self.manager.read_tables().by_remote[&remote].id;
        conn.inbox.lock().unwrap().clear();
        let state = Reliability::new(self.now());
        self.clients.push(LossyClient { conn, state, session, received: HashMap::new() });
    }

    fn transmit(&self, client: &LossyClient, packet: &Packet, stamp: &Stamp) {
        if self.link.lock().unwrap().drops() {
            return;
        }
        let peer: Arc<dyn Conn> = client.conn.clone();
        self.manager.on_packet(&peer, &packet.encode_stamped(stamp).unwrap(), 0);
    }

    fn client_send(&mut self, number: usize, packet: &Packet) {
        let now = self.now();
        let client = &mut self.clients[number];
        let fields = client.state.stamp(packet, now);
        let stamp = Stamp { session: client.session, seq: fields.seq, ack: fields.ack, ack_bits: fields.ack_bits, server_proc_us: 0 };
        self.transmit(&self.clients[number], packet, &stamp);
    }

    fn client_receive_all(&mut self, number: usize) {
        let client = &mut self.clients[number];
        let inbox = std::mem::take(&mut *client.conn.inbox.lock().unwrap());
        for wire in inbox {
            let packet = protocol::decode(&wire).unwrap();
            let is_new = client.state.on_receive(&packet);
            let is_explicit_ack = packet.msg_type == MessageType::Event
                && packet.payload.len() == MESSAGE_PAYLOAD_BYTES
                && packet.payload[0] == EVENT_ACK;
            if is_explicit_ack {
                client.state.release(u32::from_le_bytes([packet.payload[1], packet.payload[2], packet.payload[3], packet.payload[4]]));
            }
            if let Some(index) = message_index(&packet).filter(|_| is_new) {
                *client.received.entry(index).or_insert(0) += 1;
            }
        }
    }

    fn client_service(&mut self, number: usize) {
        let now = self.now();
        let result = self.clients[number].state.poll(now);
        assert!(!result.expired, "client session expired");
        for packet in &result.resends {
            let stamp = Stamp {
                session: self.clients[number].session,
                seq: packet.seq,
                ack: packet.ack,
                ack_bits: packet.ack_bits,
                server_proc_us: 0,
            };
            self.transmit(&self.clients[number], packet, &stamp);
        }
        for seq in result.explicit_acks {
            let mut payload = vec![EVENT_ACK];
            payload.extend_from_slice(&seq.to_le_bytes());
            self.client_send(number, &Packet::new(MessageType::Event, 0, payload));
        }
        if result.send_ack {
            self.client_send(number, &Packet::new(MessageType::Event, 0, vec![EVENT_ACK]));
        }
    }

    fn step(&mut self, step_number: u32) {
        self.clock.fetch_add(STEP_MS * NANOS_PER_MILLI, Ordering::Relaxed);
        for number in 0..self.clients.len() {
            if step_number < MESSAGES_PER_DIRECTION {
                self.client_send(number, &message_packet(step_number));
                self.manager.send(self.clients[number].session, &message_packet(step_number), 0);
            }
        }
        for number in 0..self.clients.len() {
            self.client_receive_all(number);
            self.client_service(number);
        }
        self.manager.poll_reliable(&mut Vec::new());
    }

    fn is_done(&self) -> bool {
        let server_side = self.counter.received.lock().unwrap();
        self.clients.iter().all(|client| {
            client.received.len() == MESSAGES_PER_DIRECTION as usize
                && server_side.get(&client.session).is_some_and(|counts| counts.len() == MESSAGES_PER_DIRECTION as usize)
        })
    }
}

fn assert_each_index_once(receiver: &str, counts: &HashMap<u32, u32>) {
    assert_eq!(counts.len(), MESSAGES_PER_DIRECTION as usize, "{receiver} got {} messages", counts.len());
    for (index, count) in counts {
        assert_eq!(*count, 1, "{receiver} got message {index} {count} times");
    }
}

#[test]
fn every_reliable_message_arrives_once_with_five_percent_loss() {
    let mut scene = Scene::new();
    let mut step_number = 0;
    while step_number < MAX_STEPS && !scene.is_done() {
        scene.step(step_number);
        step_number += 1;
    }
    assert!(scene.link.lock().unwrap().dropped > 0, "the link dropped no packet, the test proves nothing");
    let server_side = scene.counter.received.lock().unwrap();
    for client in &scene.clients {
        assert_each_index_once("client", &client.received);
        assert_each_index_once("server", &server_side[&client.session]);
    }
}

#[test]
fn no_session_ends_during_the_lossy_run() {
    let mut scene = Scene::new();
    for step_number in 0..MAX_STEPS.min(MESSAGES_PER_DIRECTION + 100) {
        scene.step(step_number);
    }
    let session_count = scene.manager.read_tables().by_id.len();
    assert_eq!(session_count, usize::from(CLIENT_COUNT));
}
