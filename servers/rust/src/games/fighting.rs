use std::sync::Arc;

use crate::match_::{Game, PlayerOutput};
use crate::metrics::Collector;
use crate::protocol::{
    MessageType, Packet, EVENT_ACK, EVENT_CHECKSUM, EVENT_DESYNC, EVENT_MATCH_START, FIGHTING_PLAYERS, FLAG_RELIABLE,
    INPUT_REDUNDANCY_MAX, XORSHIFT32_SEED,
};

#[cfg(test)]
mod tests;

const MAX_WAITING_FRAMES: usize = 8;

// Payload sizes of the fighting messages. See SPEC.md "Fighting flow".
const U32_BYTES: usize = 4;
const KIND_BYTES: usize = 1;
const BUTTONS_BYTES: usize = 2;
const INPUT_HEADER_BYTES: usize = U32_BYTES + 1;
const INPUT_MIN_BYTES: usize = INPUT_HEADER_BYTES + BUTTONS_BYTES;
const CHECKSUM_BYTES: usize = KIND_BYTES + 2 * U32_BYTES;
const RESULT_BYTES: usize = 1 + 2 * U32_BYTES;
const RESULT_SAME: u8 = 0;
const RESULT_DIFFERENT: u8 = 1;

const REASON_INVALID_INPUT: &str = "fighting input payload is not valid";
const REASON_INVALID_CHECKSUM: &str = "fighting checksum payload is not valid";
const REASON_INVALID_RESULT: &str = "fighting result payload is not valid";
const REASON_EMPTY_EVENT: &str = "fighting event has no kind byte";
const REASON_UNKNOWN_EVENT: &str = "fighting event kind is not accepted from a client";

struct FightingPlayer {
    id: u32,
    is_present: bool,
}

struct ChecksumEntry {
    frame: u32,
    hash: u32,
    slot: usize,
}

/// One packet with the slot of its sender.
struct Message {
    slot: usize,
    player: u32,
    packet: Packet,
    recv_at: i64,
}

/// Relays inputs between two players and compares their checksums and results. It does not simulate the game.
pub struct Fighting {
    output: Arc<dyn PlayerOutput>,
    collector: Arc<Collector>,
    seed: u32,
    players: Vec<FightingPlayer>,
    waiting: Vec<ChecksumEntry>,
    results: [Option<Vec<u8>>; FIGHTING_PLAYERS],
    is_result_sent: bool,
}

impl Fighting {
    /// The seed is the match ID XOR the xorshift32 seed.
    pub fn new(output: Arc<dyn PlayerOutput>, collector: Arc<Collector>, match_id: u32) -> Fighting {
        Fighting {
            output,
            collector,
            seed: match_id ^ XORSHIFT32_SEED,
            players: Vec::with_capacity(FIGHTING_PLAYERS),
            waiting: Vec::new(),
            results: [None, None],
            is_result_sent: false,
        }
    }

    fn start_match(&self) {
        for slot in 0..self.players.len() {
            self.send_to_slot(slot, reliable_event(match_start_payload(slot, self.seed)), 0);
        }
    }

    fn slot_of(&self, player: u32) -> Option<usize> {
        self.players.iter().position(|candidate| candidate.id == player)
    }

    fn send_to_slot(&self, slot: usize, packet: Packet, recv_at: i64) {
        if let Some(target) = self.players.get(slot).filter(|target| target.is_present) {
            self.output.send(target.id, &packet, recv_at);
        }
    }

    fn broadcast(&self, mut packet: Packet, trigger: &Message) {
        packet.client_time = trigger.packet.client_time;
        for slot in 0..self.players.len() {
            self.send_to_slot(slot, packet.clone(), trigger.recv_at);
        }
    }

    fn on_input(&self, input: Message) {
        if !is_valid_input(&input.packet.payload) {
            self.output.reject(input.player, REASON_INVALID_INPUT);
            return;
        }
        let relayed = Packet::new(MessageType::Input, input.packet.client_time, input.packet.payload);
        self.send_to_slot(FIGHTING_PLAYERS - 1 - input.slot, relayed, input.recv_at);
    }

    fn on_event(&mut self, event: Message) {
        match event.packet.payload.first().copied() {
            None => self.output.reject(event.player, REASON_EMPTY_EVENT),
            Some(EVENT_CHECKSUM) => self.on_checksum(event),
            Some(EVENT_ACK) => {}
            Some(_) => self.output.reject(event.player, REASON_UNKNOWN_EVENT),
        }
    }

    fn on_checksum(&mut self, event: Message) {
        let Some((frame, hash)) = checksum_fields(&event.packet.payload) else {
            self.output.reject(event.player, REASON_INVALID_CHECKSUM);
            return;
        };
        let Some(index) = self.waiting.iter().position(|entry| entry.frame == frame) else {
            self.hold_checksum(ChecksumEntry { frame, hash, slot: event.slot });
            return;
        };
        if self.waiting[index].slot == event.slot {
            return;
        }
        let first = self.waiting.remove(index);
        if first.hash != hash {
            self.collector.add_desync();
            self.broadcast(reliable_event(desync_payload(frame)), &event);
        }
    }

    fn hold_checksum(&mut self, entry: ChecksumEntry) {
        self.waiting.push(entry);
        if self.waiting.len() > MAX_WAITING_FRAMES {
            self.waiting.remove(0);
        }
    }

    fn on_result(&mut self, report: Message) {
        if report.packet.payload.len() != RESULT_BYTES {
            self.output.reject(report.player, REASON_INVALID_RESULT);
            return;
        }
        let slot = report.slot;
        if self.results[slot].is_none() {
            self.results[slot] = Some(report.packet.payload.clone());
        }
        self.finish_if_complete(&report);
    }

    fn finish_if_complete(&mut self, trigger: &Message) {
        let [Some(first), Some(second)] = &self.results else {
            return;
        };
        if self.is_result_sent {
            return;
        }
        let status = if first == second { RESULT_SAME } else { RESULT_DIFFERENT };
        let mut payload = vec![status];
        payload.extend_from_slice(first);
        self.is_result_sent = true;
        if status == RESULT_DIFFERENT {
            self.collector.add_desync();
        }
        let mut reply = Packet::new(MessageType::Result, 0, payload);
        reply.flags = FLAG_RELIABLE;
        self.broadcast(reply, trigger);
    }
}

impl Game for Fighting {
    fn on_join(&mut self, player: u32) {
        if self.players.len() >= FIGHTING_PLAYERS {
            return;
        }
        self.players.push(FightingPlayer { id: player, is_present: true });
        if self.players.len() == FIGHTING_PLAYERS {
            self.start_match();
        }
    }

    fn on_leave(&mut self, player: u32) {
        if let Some(slot) = self.slot_of(player) {
            self.players[slot].is_present = false;
        }
    }

    fn on_packet(&mut self, player: u32, packet: Packet, recv_at: i64) {
        let Some(slot) = self.slot_of(player) else {
            return;
        };
        let message = Message { slot, player, packet, recv_at };
        match message.packet.msg_type {
            MessageType::Input => self.on_input(message),
            MessageType::Event => self.on_event(message),
            MessageType::Result => self.on_result(message),
            _ => {}
        }
    }
}

fn is_valid_input(payload: &[u8]) -> bool {
    if payload.len() < INPUT_MIN_BYTES {
        return false;
    }
    let count = usize::from(payload[U32_BYTES]);
    (1..=INPUT_REDUNDANCY_MAX).contains(&count) && payload.len() == INPUT_HEADER_BYTES + BUTTONS_BYTES * count
}

fn reliable_event(payload: Vec<u8>) -> Packet {
    let mut packet = Packet::new(MessageType::Event, 0, payload);
    packet.flags = FLAG_RELIABLE;
    packet
}

fn match_start_payload(slot: usize, seed: u32) -> Vec<u8> {
    let mut payload = vec![EVENT_MATCH_START, slot as u8];
    payload.extend_from_slice(&seed.to_le_bytes());
    payload
}

fn desync_payload(frame: u32) -> Vec<u8> {
    let mut payload = vec![EVENT_DESYNC];
    payload.extend_from_slice(&frame.to_le_bytes());
    payload
}

/// Reads frame and hash from a checksum event payload. It returns None when the size is wrong.
fn checksum_fields(payload: &[u8]) -> Option<(u32, u32)> {
    if payload.len() != CHECKSUM_BYTES {
        return None;
    }
    let read = |offset: usize| u32::from_le_bytes([payload[offset], payload[offset + 1], payload[offset + 2], payload[offset + 3]]);
    Some((read(KIND_BYTES), read(KIND_BYTES + U32_BYTES)))
}
