//! Owns player sessions. It checks every packet before a game sees it.

#[cfg(test)]
mod tests;

use std::collections::HashMap;
use std::net::SocketAddr;
use std::sync::atomic::{AtomicI64, AtomicU32, Ordering};
use std::sync::{Arc, OnceLock, PoisonError, RwLock, RwLockReadGuard, RwLockWriteGuard};
use std::time::Duration;

use tokio::sync::watch;

use crate::applog::{self, Fields, Limiter};
use crate::metrics::Collector;
use crate::protocol::{self, MessageType, Packet, Scenario};
use crate::transport::{now, Conn, Handler};

pub const IDLE_TIMEOUT: Duration = Duration::from_secs(30);
pub const MAX_SESSIONS: usize = 200_000;
const IDLE_SWEEP_INTERVAL: Duration = Duration::from_secs(1);
const NANOS_PER_MICRO: i64 = 1000;

const REASON_NON_BINARY_FRAME: &str = "non-binary WebSocket frame";
const REASON_OTHER_SCENARIO: &str = "join for another scenario";
const REASON_SESSION_LIMIT: &str = "session limit reached";
const REASON_UNKNOWN_SESSION: &str = "unknown session";
const REASON_OTHER_REMOTE: &str = "session used from another remote";
const MESSAGE_REJECTED: &str = "packet rejected";

/// Receives the events of valid sessions. Matchmaking implements it.
pub trait Listener: Send + Sync {
    fn on_join(&self, player: u32);
    fn on_packet(&self, player: u32, packet: Packet, recv_at: i64);
    fn on_leave(&self, player: u32);
}

struct Session {
    id: u32,
    conn: Arc<dyn Conn>,
    out_seq: AtomicU32,
    last_seen: AtomicI64,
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
        if let Some(listener) = self.listener.get() {
            listener.on_packet(found.id, packet, recv_at);
        }
    }

    /// Sends a packet to a player. `recv_at` is the arrival time of the packet that caused it, or 0.
    pub fn send(&self, player: u32, packet: &Packet, recv_at: i64) {
        let found = self.read_tables().by_id.get(&player).cloned();
        if let Some(found) = found {
            self.send_to_session(&found, packet, recv_at);
        }
    }

    fn send_to_session(&self, target: &Session, packet: &Packet, recv_at: i64) {
        let seq = target.out_seq.fetch_add(1, Ordering::Relaxed).wrapping_add(1);
        let proc_us = self.measure_proc_us(recv_at);
        let result = packet
            .encode_with(target.id, seq, proc_us)
            .map_err(|error| error.to_string())
            .and_then(|wire| {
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
        self.collector.add_packet_in(data.len());
        let packet = match protocol::decode(data) {
            Ok(packet) => packet,
            Err(error) => {
                let size = data.len();
                self.reject(error.reason(), from, || vec![("bytes", size.into())]);
                return;
            }
        };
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
