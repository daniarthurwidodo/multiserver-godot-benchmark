use std::io;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::Mutex;

use super::*;
use crate::protocol::MessageType;

const ECHO_ID: u8 = 1;
const ROOM_ID: u8 = 2;
const JOIN_TIME: u64 = 1_000_000;

pub(super) struct FakeConn {
    remote: SocketAddr,
    is_lossy: bool,
    sent: Mutex<Vec<Vec<u8>>>,
    closed: AtomicBool,
}

impl FakeConn {
    /// A UDP-like connection.
    pub(super) fn new(port: u16) -> Arc<FakeConn> {
        FakeConn::with_loss(port, true)
    }

    pub(super) fn with_loss(port: u16, is_lossy: bool) -> Arc<FakeConn> {
        let remote: SocketAddr = format!("127.0.0.1:{port}").parse().unwrap();
        Arc::new(FakeConn { remote, is_lossy, sent: Mutex::new(Vec::new()), closed: AtomicBool::new(false) })
    }

    pub(super) fn sent_packets(&self) -> Vec<Packet> {
        self.sent.lock().unwrap().iter().map(|wire| protocol::decode(wire).unwrap()).collect()
    }

    pub(super) fn take_packets(&self) -> Vec<Packet> {
        let wires = std::mem::take(&mut *self.sent.lock().unwrap());
        wires.iter().map(|wire| protocol::decode(wire).unwrap()).collect()
    }

    pub(super) fn is_closed(&self) -> bool {
        self.closed.load(Ordering::Relaxed)
    }
}

impl Conn for FakeConn {
    fn remote(&self) -> SocketAddr {
        self.remote
    }

    fn is_lossy(&self) -> bool {
        self.is_lossy
    }

    fn send(&self, data: Vec<u8>) -> io::Result<()> {
        self.sent.lock().unwrap().push(data);
        Ok(())
    }

    fn close(&self) {
        self.closed.store(true, Ordering::Relaxed);
    }
}

#[derive(Debug, PartialEq)]
enum Event {
    Join(u32),
    Packet(u32, u64),
    Leave(u32),
}

#[derive(Default)]
struct RecordingListener {
    events: Mutex<Vec<Event>>,
}

impl Listener for RecordingListener {
    fn on_join(&self, player: u32) {
        self.events.lock().unwrap().push(Event::Join(player));
    }

    fn on_packet(&self, player: u32, packet: Packet, _recv_at: i64) {
        self.events.lock().unwrap().push(Event::Packet(player, packet.client_time));
    }

    fn on_leave(&self, player: u32) {
        self.events.lock().unwrap().push(Event::Leave(player));
    }
}

struct Fixture {
    manager: Manager,
    collector: Arc<Collector>,
    listener: Arc<RecordingListener>,
}

fn fixture_with_limit(max_sessions: usize) -> Fixture {
    let collector = Arc::new(Collector::new("rust", "echo"));
    let manager = Manager::with_limit(Scenario::Echo, collector.clone(), max_sessions);
    let listener = Arc::new(RecordingListener::default());
    manager.set_listener(listener.clone());
    Fixture { manager, collector, listener }
}

fn fixture() -> Fixture {
    fixture_with_limit(MAX_SESSIONS)
}

fn join_wire(scenario_id: u8) -> Vec<u8> {
    Packet::new(MessageType::Join, JOIN_TIME, vec![scenario_id]).encode().unwrap()
}

fn ping_wire(session: u32, client_time: u64) -> Vec<u8> {
    let mut packet = Packet::new(MessageType::Ping, client_time, vec![1, 2, 3, 4]);
    packet.session = session;
    packet.encode().unwrap()
}

fn as_conn(conn: &Arc<FakeConn>) -> Arc<dyn Conn> {
    conn.clone()
}

fn join(fixture: &Fixture, conn: &Arc<FakeConn>) -> u32 {
    fixture.manager.on_packet(&as_conn(conn), &join_wire(ECHO_ID), now());
    conn.sent_packets().last().expect("welcome").session
}

#[test]
fn join_creates_a_session_and_sends_welcome() {
    let fixture = fixture();
    let conn = FakeConn::new(5000);
    let session = join(&fixture, &conn);
    let welcome = &conn.sent_packets()[0];
    assert_eq!(welcome.msg_type, MessageType::Welcome);
    assert_eq!((welcome.client_time, welcome.seq, session > 0), (JOIN_TIME, 1, true));
    assert!(welcome.payload.is_empty());
    assert_eq!(*fixture.listener.events.lock().unwrap(), vec![Event::Join(session)]);
    assert_eq!(fixture.collector.flush().clients, 1);
}

#[test]
fn join_again_from_the_same_address_keeps_the_session_and_sends_welcome_again() {
    let fixture = fixture();
    let conn = FakeConn::new(5000);
    let first = join(&fixture, &conn);
    let second = join(&fixture, &conn);
    assert_eq!(first, second);
    assert_eq!(conn.sent_packets().len(), 2);
    assert_eq!(fixture.listener.events.lock().unwrap().len(), 1);
}

#[test]
fn two_addresses_get_two_sessions() {
    let fixture = fixture();
    let first = join(&fixture, &FakeConn::new(5000));
    let second = join(&fixture, &FakeConn::new(5001));
    assert_ne!(first, second);
}

#[test]
fn join_for_another_scenario_is_rejected() {
    let fixture = fixture();
    let conn = FakeConn::new(5000);
    fixture.manager.on_packet(&as_conn(&conn), &join_wire(ROOM_ID), now());
    assert!(conn.sent_packets().is_empty());
    let line = fixture.collector.flush();
    assert_eq!((line.errors, line.clients), (1, 0));
}

#[test]
fn packet_from_another_address_is_rejected_and_not_forwarded() {
    let fixture = fixture();
    let owner = FakeConn::new(5000);
    let thief = FakeConn::new(5001);
    let session = join(&fixture, &owner);
    fixture.manager.on_packet(&as_conn(&thief), &ping_wire(session, 7), now());
    assert!(thief.sent_packets().is_empty());
    assert_eq!(fixture.collector.flush().errors, 1);
    assert_eq!(*fixture.listener.events.lock().unwrap(), vec![Event::Join(session)]);

    fixture.manager.on_packet(&as_conn(&owner), &ping_wire(session, 8), now());
    assert_eq!(*fixture.listener.events.lock().unwrap(), vec![Event::Join(session), Event::Packet(session, 8)]);
}

#[test]
fn unknown_session_and_invalid_packets_count_errors_and_get_no_reply() {
    let fixture = fixture();
    let conn = FakeConn::new(5000);
    let session = join(&fixture, &conn);
    let mut wrong_version = ping_wire(session, 1);
    wrong_version[0] = 2;
    let bad_packets = [ping_wire(session + 99, 1), wrong_version, vec![1, 2, 3], vec![0; protocol::MAX_PACKET_BYTES + 1]];
    for bad in &bad_packets {
        fixture.manager.on_packet(&as_conn(&conn), bad, now());
    }
    fixture.manager.on_invalid(&as_conn(&conn));
    assert_eq!(conn.sent_packets().len(), 1);
    assert_eq!(fixture.collector.flush().errors, bad_packets.len() as u64 + 1);
}

#[test]
fn send_sets_session_growing_seq_and_server_proc() {
    let fixture = fixture();
    let conn = FakeConn::new(5000);
    let session = join(&fixture, &conn);
    let reply = Packet::new(MessageType::Ping, 5, vec![9; 8]);
    fixture.manager.send(session, &reply, now());
    fixture.manager.send(session, &reply, 0);
    let sent = conn.sent_packets();
    assert_eq!((sent[1].session, sent[1].seq, sent[2].seq), (session, 2, 3));
    assert!(sent[1].server_proc_us < 1_000_000);
    assert_eq!(sent[2].server_proc_us, 0);
    assert_eq!(sent[1].payload, vec![9; 8]);
    fixture.manager.send(session + 1, &reply, 0);
    assert_eq!(conn.sent_packets().len(), 3);
}

#[test]
fn session_limit_rejects_a_new_join_but_not_a_repeat() {
    let fixture = fixture_with_limit(1);
    let first = FakeConn::new(5000);
    let second = FakeConn::new(5001);
    join(&fixture, &first);
    fixture.manager.on_packet(&as_conn(&second), &join_wire(ECHO_ID), now());
    assert!(second.sent_packets().is_empty());
    join(&fixture, &first);
    let line = fixture.collector.flush();
    assert_eq!((line.errors, line.clients), (1, 1));
}

#[test]
fn close_removes_the_session_tells_the_listener_and_counts_a_disconnect() {
    let fixture = fixture();
    let conn = FakeConn::new(5000);
    let session = join(&fixture, &conn);
    fixture.manager.on_close(&as_conn(&conn));
    assert!(conn.closed.load(Ordering::Relaxed));
    let line = fixture.collector.flush();
    assert_eq!((line.clients, line.disconnects), (0, 1));
    assert_eq!(*fixture.listener.events.lock().unwrap(), vec![Event::Join(session), Event::Leave(session)]);

    fixture.manager.on_close(&as_conn(&conn));
    assert_eq!(fixture.collector.flush().disconnects, 0);
    fixture.manager.on_packet(&as_conn(&conn), &ping_wire(session, 1), now());
    assert_eq!(fixture.collector.flush().errors, 1);
}

#[test]
fn sweeper_removes_only_idle_sessions() {
    let fixture = fixture();
    let idle = FakeConn::new(5000);
    let active = FakeConn::new(5001);
    let idle_session = join(&fixture, &idle);
    join(&fixture, &active);
    let old = now() - i64::try_from(IDLE_TIMEOUT.as_nanos()).unwrap() - 1;
    let idle_entry = fixture.manager.read_tables().by_id.get(&idle_session).cloned().unwrap();
    idle_entry.last_seen.store(old, Ordering::Relaxed);
    fixture.manager.remove_idle();
    assert!(idle.closed.load(Ordering::Relaxed));
    assert!(!active.closed.load(Ordering::Relaxed));
    assert_eq!(fixture.collector.flush().clients, 1);
}

#[test]
fn ids_skip_zero_and_ids_in_use_after_a_wrap() {
    let mut tables = Tables { next_id: u32::MAX - 1, ..Tables::default() };
    let conn = as_conn(&FakeConn::new(1));
    let in_use = Arc::new(Session { id: 1, conn, out_seq: AtomicU32::new(0), last_seen: AtomicI64::new(0), reliable: None });
    tables.by_id.insert(1, in_use);
    assert_eq!(allocate_id(&mut tables), u32::MAX);
    assert_eq!(allocate_id(&mut tables), 2);
}
