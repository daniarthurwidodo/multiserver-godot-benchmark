//! Puts players in matches.

use std::collections::HashMap;
use std::sync::{Arc, PoisonError, RwLock};

use crate::applog::Limiter;
use crate::match_::{Game, Match};
use crate::metrics::Collector;
use crate::protocol::Packet;
use crate::session::Listener;

const REASON_NO_MATCH: &str = "player has no match";
const REASON_INBOX_FULL: &str = "match inbox full";
const MESSAGE_DROPPED: &str = "packet dropped";

/// Makes the rules for one new match.
pub type GameFactory = Box<dyn Fn() -> Box<dyn Game> + Send + Sync>;

/// One match and the count of its players. A leaving player does not free a place.
struct Room {
    handle: Match,
    joined: usize,
    present: usize,
}

#[derive(Default)]
struct Tables {
    rooms: HashMap<u64, Room>,
    room_of_player: HashMap<u32, u64>,
    open_room: Option<u64>,
    next_room_id: u64,
}

/// Puts players in the open match in order of arrival. The open match closes when it holds
/// `players_per_match` players. The next player opens a new match.
pub struct Matchmaker {
    tables: RwLock<Tables>,
    players_per_match: usize,
    factory: GameFactory,
    collector: Arc<Collector>,
    dropped: Limiter,
}

impl Matchmaker {
    pub fn new(factory: GameFactory, players_per_match: usize, collector: Arc<Collector>) -> Matchmaker {
        Matchmaker {
            tables: RwLock::new(Tables::default()),
            players_per_match,
            factory,
            collector,
            dropped: Limiter::new(),
        }
    }

    fn drop_packet(&self, reason: &'static str, player: u32) {
        self.collector.add_error();
        self.dropped.warn(MESSAGE_DROPPED, || vec![("reason", reason.into()), ("session", player.into())]);
    }
}

impl Listener for Matchmaker {
    /// Queues the join event while it holds the lock. This keeps the join order of a match equal to the order of the places.
    fn on_join(&self, player: u32) {
        let mut tables = self.tables.write().unwrap_or_else(PoisonError::into_inner);
        let room_id = match tables.open_room {
            Some(room_id) => room_id,
            None => {
                tables.next_room_id += 1;
                let room_id = tables.next_room_id;
                let room = Room { handle: Match::start((self.factory)()), joined: 0, present: 0 };
                tables.rooms.insert(room_id, room);
                room_id
            }
        };
        let Some(room) = tables.rooms.get_mut(&room_id) else {
            return;
        };
        room.joined += 1;
        room.present += 1;
        let is_full = room.joined >= self.players_per_match;
        room.handle.join(player);
        tables.open_room = if is_full { None } else { Some(room_id) };
        tables.room_of_player.insert(player, room_id);
    }

    fn on_packet(&self, player: u32, packet: Packet, recv_at: i64) {
        let tables = self.tables.read().unwrap_or_else(PoisonError::into_inner);
        let Some(room) = tables.room_of_player.get(&player).and_then(|room_id| tables.rooms.get(room_id)) else {
            drop(tables);
            self.drop_packet(REASON_NO_MATCH, player);
            return;
        };
        let was_delivered = room.handle.deliver(player, packet, recv_at);
        drop(tables);
        if !was_delivered {
            self.drop_packet(REASON_INBOX_FULL, player);
        }
    }

    fn on_leave(&self, player: u32) {
        let mut tables = self.tables.write().unwrap_or_else(PoisonError::into_inner);
        let Some(room_id) = tables.room_of_player.remove(&player) else {
            return;
        };
        let Some(room) = tables.rooms.get_mut(&room_id) else {
            return;
        };
        room.present -= 1;
        room.handle.leave(player);
        if room.present > 0 {
            return;
        }
        room.handle.stop();
        tables.rooms.remove(&room_id);
        if tables.open_room == Some(room_id) {
            tables.open_room = None;
        }
    }
}

#[cfg(test)]
mod tests;
