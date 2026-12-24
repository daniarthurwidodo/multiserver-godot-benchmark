//! Owns player sessions. It checks every packet before a game sees it.

mod reliability;

#[cfg(test)]
mod lossy_tests;
#[cfg(test)]
mod reliability_tests;
#[cfg(test)]
mod reliable_session_tests;
#[cfg(test)]
mod tests;

use std::collections::HashMap;
use std::net::SocketAddr;
use std::sync::atomic::{AtomicI64, AtomicU32, Ordering};
use std::sync::{Arc, Mutex, MutexGuard, OnceLock, PoisonError, RwLock, RwLockReadGuard, RwLockWriteGuard};
use std::time::Duration;

use tokio::sync::watch;

use crate::applog::{self, Fields, Limiter};
use crate::metrics::Collector;
use crate::protocol::{self, CodecError, MessageType, Packet, Scenario, Stamp, ACK_DELAY_MS, EVENT_ACK};
use crate::transport::{now, Conn, Handler};
use reliability::Reliability;

pub const IDLE_TIMEOUT: Duration = Duration::from_secs(30);
pub const MAX_SESSIONS: usize = 200_000;
const IDLE_SWEEP_INTERVAL: Duration = Duration::from_secs(1);
const NANOS_PER_MICRO: i64 = 1000;
/// The poll runs twice in each ack delay, so an ack event is at most half a delay late.
const RELIABILITY_TICK: Duration = Duration::from_millis(ACK_DELAY_MS as u64 / 2);
const ACK_EVENT_SEQ_BYTES: usize = 4;

const REASON_NON_BINARY_FRAME: &str = "non-binary WebSocket frame";
const REASON_OTHER_SCENARIO: &str = "join for another scenario";
const REASON_SESSION_LIMIT: &str = "session limit reached";
const REASON_UNKNOWN_SESSION: &str = "unknown session";
const REASON_OTHER_REMOTE: &str = "session used from another remote";
const REASON_BAD_ACK_EVENT: &str = "ack event payload is not valid";
const MESSAGE_REJECTED: &str = "packet rejected";

/// Receives the events of valid sessions. Matchmaking implements it.
pub trait Listener: Send + Sync {
    fn on_join(&self, player: u32);
    fn on_packet(&self, player: u32, packet: Packet, recv_at: i64);
    fn on_leave(&self, player: u32);
}

/// The scenarios that use the UDP reliability layer. See SPEC.md "Reliability".
fn uses_reliability(scenario: Scenario) -> bool {
    scenario == Scenario::Fighting
}

struct Session {
    id: u32,
    conn: Arc<dyn Conn>,
    out_seq: AtomicU32,
    last_seen: AtomicI64,
    /// None when the scenario or the transport needs no reliability layer.
    reliable: Option<Mutex<Reliability>>,
}

impl Session {
    fn reliability(&self) -> Option<MutexGuard<'_, Reliability>> {
        self.reliable.as_ref().map(|state| state.lock().unwrap_or_else(PoisonError::into_inner))
    }
}

/// The ack event that tells the sender it can release one seq: the kind byte and the seq (u32, little-endian).
fn explicit_ack_payload(seq: u32) -> Vec<u8> {
    let mut payload = vec![EVENT_ACK];
    payload.extend_from_slice(&seq.to_le_bytes());
    payload
}

#[derive(Default)]
struct Tables {
    by_id: HashMap<u32, Arc<Session>>,
    by_remote: HashMap<SocketAddr, Arc<Session>>,
    next_id: u32,
}

pub struct Manager {
    scenario: Scenario,
    collector: Arc<Collector>,
    listener: OnceLock<Arc<dyn Listener>>,
    rejected: Limiter,
    max_sessions: usize,
    use_reliable: bool,
    clock: Box<dyn Fn() -> i64 + Send + Sync>,
    tables: RwLock<Tables>,
}

impl Manager {
    pub fn new(scenario: Scenario, collector: Arc<Collector>) -> Manager {
        Manager::with_limit(scenario, collector, MAX_SESSIONS)
    }

    pub fn with_limit(scenario: Scenario, collector: Arc<Collector>, max_sessions: usize) -> Manager {
        Manager {
            scenario,
            collector,
            listener: OnceLock::new(),
            rejected: Limiter::new(),
            max_sessions,
            use_reliable: uses_reliability(scenario),
            clock: Box::new(now),
            tables: RwLock::new(Tables::default()),
        }
    }

    /// Sets the listener once. A second call is ignored.
    pub fn set_listener(&self, listener: Arc<dyn Listener>) {
        if self.listener.set(listener).is_err() {
            applog::warn("session listener is already set", Vec::new());
        }
    }

    fn read_tables(&self) -> RwLockReadGuard<'_, Tables> {
        self.tables.read().unwrap_or_else(PoisonError::into_inner)
    }

    fn write_tables(&self) -> RwLockWriteGuard<'_, Tables> {
        self.tables.write().unwrap_or_else(PoisonError::into_inner)
    }

    fn reject(&self, reason: &'static str, from: &Arc<dyn Conn>, extra: impl FnOnce() -> Fields) {
        self.collector.add_error();
        self.rejected.warn(MESSAGE_REJECTED, || {
            let mut fields: Fields = vec![("reason", reason.into()), ("remote", from.remote().to_string().into())];
            fields.extend(extra());
            fields
        });
    }

    /// Counts one error for a packet that a game dropped.
    pub fn reject_game_packet(&self, player: u32, reason: &'static str) {
        self.collector.add_error();
        self.rejected.warn(MESSAGE_REJECTED, || vec![("reason", reason.into()), ("session", player.into())]);
    }

    fn handle_join(&self, from: &Arc<dyn Conn>, packet: &Packet, recv_at: i64) {
        let scenario_id = packet.payload.first().copied().unwrap_or(0);
        if scenario_id != self.scenario.id() {
            let want = self.scenario.id();
            self.reject(REASON_OTHER_SCENARIO, from, || {
                vec![("got", u32::from(scenario_id).into()), ("want", u32::from(want).into())]
            });
            return;
        }
        let Some((joined, is_new)) = self.find_or_create(from) else {
            self.reject(REASON_SESSION_LIMIT, from, Vec::new);
            return;
        };
        if is_new {
            if let Some(listener) = self.listener.get() {
                listener.on_join(joined.id);
            }
        }
        let welcome = Packet::new(MessageType::Welcome, packet.client_time, Vec::new());
        self.send_to_session(&joined, &welcome, recv_at);
    }

    /// Sets `last_seen` before the session is visible, so the sweeper cannot remove a new session.
    fn find_or_create(&self, from: &Arc<dyn Conn>) -> Option<(Arc<Session>, bool)> {
        let mut tables = self.write_tables();
        if let Some(existing) = tables.by_remote.get(&from.remote()) {
            existing.last_seen.store(now(), Ordering::Relaxed);
            return Some((existing.clone(), false));
        }
        if tables.by_id.len() >= self.max_sessions {
            return None;
        }
        let id = allocate_id(&mut tables);
        let created = Arc::new(Session {
            id,
            conn: from.clone(),
            out_seq: AtomicU32::new(0),
            last_seen: AtomicI64::new(now()),
            reliable: (self.use_reliable && from.is_lossy()).then(|| Mutex::new(Reliability::new((self.clock)()))),
        });
        tables.by_id.insert(id, created.clone());
        tables.by_remote.insert(from.remote(), created.clone());
        self.collector.add_clients(1);
        applog::debug("session created", vec![("session", id.into()), ("remote", from.remote().to_string().into())]);
        Some((created, true))
    }

    fn handle_session_packet(&self, from: &Arc<dyn Conn>, packet: Packet, recv_at: i64) {
        let found = self.read_tables().by_id.get(&packet.session).cloned();
        let Some(found) = found else {
            let (session, type_name) = (packet.session, packet.msg_type.name());
            self.reject(REASON_UNKNOWN_SESSION, from, || vec![("session", session.into()), ("type", type_name.into())]);
            return;
        };
        if found.conn.remote() != from.remote() {
            let session = packet.session;
            self.reject(REASON_OTHER_REMOTE, from, || vec![("session", session.into())]);
            return;
        }
        found.last_seen.store(now(), Ordering::Relaxed);
        if self.handle_ack_event(&found, &packet) {
            return;
        }
        if let Some(listener) = self.listener.get() {
            listener.on_packet(found.id, packet, recv_at);
        }
    }

    /// Reads an ack event of a UDP session. The game never sees it.
    /// The payload is the kind byte alone, or the kind byte and the seq that the sender can release.
    fn handle_ack_event(&self, found: &Session, packet: &Packet) -> bool {
        let is_ack = packet.msg_type == MessageType::Event && packet.payload.first() == Some(&EVENT_ACK);
        let Some(mut state) = found.reliability().filter(|_| is_ack) else {
            return false;
        };
        let payload = &packet.payload[1..];
        if let Ok(seq_bytes) = <[u8; ACK_EVENT_SEQ_BYTES]>::try_from(payload) {
            state.release(u32::from_le_bytes(seq_bytes));
            return true;
        }
        drop(state);
        if !payload.is_empty() {
            let (session, bytes) = (found.id, packet.payload.len());
            self.reject(REASON_BAD_ACK_EVENT, &found.conn, || vec![("session", session.into()), ("bytes", bytes.into())]);
        }
        true
    }

    /// Reads the ack fields of a packet and tells if the session saw its seq before.
    /// A duplicate counts as nothing: no packets_in, no error.
    fn is_duplicate(&self, from: &Arc<dyn Conn>, packet: &Packet) -> bool {
        if !self.use_reliable || packet.msg_type == MessageType::Join {
            return false;
        }
        let found = self.read_tables().by_id.get(&packet.session).cloned();
        let Some(found) = found.filter(|candidate| candidate.conn.remote() == from.remote()) else {
            return false;
        };
        found.reliability().is_some_and(|mut state| !state.on_receive(packet))
    }

    /// Sends a packet to a player. `recv_at` is the arrival time of the packet that caused it, or 0.
    pub fn send(&self, player: u32, packet: &Packet, recv_at: i64) {
        let found = self.read_tables().by_id.get(&player).cloned();
        if let Some(found) = found {
            self.send_to_session(&found, packet, recv_at);
        }
    }

    fn send_to_session(&self, target: &Session, packet: &Packet, recv_at: i64) {
        let (seq, ack, ack_bits) = match target.reliability() {
            Some(mut state) => {
                let fields = state.stamp(packet, (self.clock)());
                (fields.seq, fields.ack, fields.ack_bits)
            }
            None => (target.out_seq.fetch_add(1, Ordering::Relaxed).wrapping_add(1), packet.ack, packet.ack_bits),
        };
        let server_proc_us = self.measure_proc_us(recv_at);
        let stamp = Stamp { session: target.id, seq, ack, ack_bits, server_proc_us };
        self.write(target, packet.encode_stamped(&stamp));
    }

    /// Sends the encoded packet and counts it. A resend uses it too.
    fn write(&self, target: &Session, encoded: Result<Vec<u8>, CodecError>) {
        let result = encoded.map_err(|error| error.to_string()).and_then(|wire| {
            let size = wire.len();
            target.conn.send(wire).map(|()| size).map_err(|error| error.to_string())
        });
        match result {
            Ok(size) => self.collector.add_packet_out(size),
            Err(error) => {
                self.collector.add_error();
                self.rejected.warn("send failed", || {
                    vec![
                        ("session", target.id.into()),
                        ("remote", target.conn.remote().to_string().into()),
                        ("error", error.into()),
                    ]
                });
            }
        }
    }

    /// Returns the time from the socket read to now in microseconds, and records it.
    fn measure_proc_us(&self, recv_at: i64) -> u32 {
        if recv_at == 0 {
            return 0;
        }
        let micros = ((now() - recv_at) / NANOS_PER_MICRO).max(0);
        self.collector.record_proc(micros);
        u32::try_from(micros).unwrap_or(u32::MAX)
    }

    fn remove(&self, target: &Arc<Session>) {
        let was_present = {
            let mut tables = self.write_tables();
            let was_present = tables.by_id.remove(&target.id).is_some();
            let remote = target.conn.remote();
            if tables.by_remote.get(&remote).is_some_and(|owner| owner.id == target.id) {
                tables.by_remote.remove(&remote);
            }
            was_present
        };
        if !was_present {
            return;
        }
        self.collector.add_clients(-1);
        self.collector.add_disconnect();
        applog::debug(
            "session removed",
            vec![("session", target.id.into()), ("remote", target.conn.remote().to_string().into())],
        );
        if let Some(listener) = self.listener.get() {
            listener.on_leave(target.id);
        }
        target.conn.close();
    }

    /// Removes sessions that sent no packet for `IDLE_TIMEOUT`, once each second, until shutdown.
    pub async fn run_sweeper(&self, mut shutdown: watch::Receiver<bool>) {
        let mut ticker = tokio::time::interval(IDLE_SWEEP_INTERVAL);
        ticker.set_missed_tick_behavior(tokio::time::MissedTickBehavior::Delay);
        loop {
            tokio::select! {
                _ = shutdown.changed() => return,
                _ = ticker.tick() => self.remove_idle(),
            }
        }
    }

    /// Resends reliable packets and sends ack events until shutdown. One interval task serves every session.
    pub async fn run_reliability(&self, mut shutdown: watch::Receiver<bool>) {
        if !self.use_reliable {
            return;
        }
        let mut ticker = tokio::time::interval(RELIABILITY_TICK);
        ticker.set_missed_tick_behavior(tokio::time::MissedTickBehavior::Delay);
        let mut polled: Vec<Arc<Session>> = Vec::new();
        loop {
            tokio::select! {
                _ = shutdown.changed() => return,
                _ = ticker.tick() => self.poll_reliable(&mut polled),
            }
        }
    }

    /// `polled` is a buffer that only the polling task uses.
    fn poll_reliable(&self, polled: &mut Vec<Arc<Session>>) {
        polled.clear();
        polled.extend(self.read_tables().by_id.values().filter(|candidate| candidate.reliable.is_some()).cloned());
        for target in polled.iter() {
            self.service(target);
        }
        polled.clear();
    }

    fn service(&self, target: &Arc<Session>) {
        let Some(result) = target.reliability().map(|mut state| state.poll((self.clock)())) else {
            return;
        };
        if result.expired {
            applog::warn(
                "session ended: reliable packet not acknowledged",
                vec![("session", target.id.into()), ("remote", target.conn.remote().to_string().into())],
            );
            self.remove(target);
            return;
        }
        for packet in &result.resends {
            self.write(target, packet.encode_with(target.id, packet.seq, 0));
        }
        for seq in result.explicit_acks {
            self.send_to_session(target, &Packet::new(MessageType::Event, 0, explicit_ack_payload(seq)), 0);
        }
        if result.send_ack {
            self.send_to_session(target, &Packet::new(MessageType::Event, 0, vec![EVENT_ACK]), 0);
        }
    }

    fn remove_idle(&self) {
        let cutoff = now() - i64::try_from(IDLE_TIMEOUT.as_nanos()).unwrap_or(i64::MAX);
        let idle: Vec<Arc<Session>> = self
            .read_tables()
            .by_id
            .values()
            .filter(|candidate| candidate.last_seen.load(Ordering::Relaxed) < cutoff)
            .cloned()
            .collect();
        for candidate in &idle {
            self.remove(candidate);
        }
    }
}

/// Skips 0, which means "no session" on the wire, and IDs still in use after a wrap.
/// The caller holds the lock and has checked the session limit, so a free ID exists.
fn allocate_id(tables: &mut Tables) -> u32 {
    loop {
        tables.next_id = tables.next_id.wrapping_add(1);
        if tables.next_id != 0 && !tables.by_id.contains_key(&tables.next_id) {
            return tables.next_id;
        }
    }
}

impl Handler for Manager {
    fn on_packet(&self, from: &Arc<dyn Conn>, data: &[u8], recv_at: i64) {
        let packet = match protocol::decode(data) {
            Ok(packet) => packet,
            Err(error) => {
                self.collector.add_packet_in(data.len());
                let size = data.len();
                self.reject(error.reason(), from, || vec![("bytes", size.into())]);
                return;
            }
        };
        if self.is_duplicate(from, &packet) {
            return;
        }
        self.collector.add_packet_in(data.len());
        if packet.msg_type == MessageType::Join {
            self.handle_join(from, &packet, recv_at);
            return;
        }
        self.handle_session_packet(from, packet, recv_at);
    }

    fn on_invalid(&self, from: &Arc<dyn Conn>) {
        self.reject(REASON_NON_BINARY_FRAME, from, Vec::new);
    }

    fn on_close(&self, from: &Arc<dyn Conn>) {
        let found = self.read_tables().by_remote.get(&from.remote()).cloned();
        if let Some(found) = found {
            self.remove(&found);
        }
    }
}
