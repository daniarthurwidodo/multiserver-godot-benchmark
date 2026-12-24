//! The UDP reliability layer of one session: sequence numbers, acks, the receive window and resends.
//! It has no clock. The caller passes the time in nanoseconds.

use crate::protocol::{Packet, ACK_DELAY_MS, FLAG_RELIABLE, RETRANSMIT_ATTEMPTS, RETRANSMIT_MS};

const NANOS_PER_MILLI: i64 = 1_000_000;
const RETRANSMIT_INTERVAL: i64 = RETRANSMIT_MS * NANOS_PER_MILLI;
const ACK_DELAY: i64 = ACK_DELAY_MS * NANOS_PER_MILLI;
const RECEIVE_WINDOW_SIZE: u32 = 64;
const ACK_BITS_COUNT: u32 = 32;

/// The header fields of a stamped packet.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub(super) struct SendFields {
    pub seq: u32,
    pub ack: u32,
    pub ack_bits: u32,
}

struct PendingPacket {
    packet: Packet,
    last_sent_at: i64,
    resends: u32,
}

/// What one poll found: packets to resend, explicit acks to send, and the state of the session.
#[derive(Default)]
pub(super) struct PollResult {
    pub resends: Vec<Packet>,
    pub explicit_acks: Vec<u32>,
    pub send_ack: bool,
    pub expired: bool,
}

pub(super) struct Reliability {
    next_seq: u32,
    /// The highest seq received, 0 before the first packet.
    highest: u32,
    /// Bit i = the packet `highest - i` arrived.
    window: u64,
    ack_pending: bool,
    last_sent_at: i64,
    pending: Vec<PendingPacket>,
    /// Seqs that `ack_bits` can no longer name (more than 32 below `highest`).
    explicit_acks: Vec<u32>,
}

impl Reliability {
    pub fn new(now: i64) -> Reliability {
        Reliability {
            next_seq: 0,
            highest: 0,
            window: 0,
            ack_pending: false,
            last_sent_at: now,
            pending: Vec::new(),
            explicit_acks: Vec::new(),
        }
    }

    /// Gives the packet its seq and ack fields. It keeps a reliable packet for resend.
    pub fn stamp(&mut self, packet: &Packet, now: i64) -> SendFields {
        self.next_seq = self.next_seq.wrapping_add(1);
        let fields = SendFields { seq: self.next_seq, ack: self.highest, ack_bits: self.ack_bits() };
        self.mark_sent(now);
        if packet.flags & FLAG_RELIABLE != 0 {
            let mut kept = packet.clone();
            (kept.seq, kept.ack, kept.ack_bits) = (fields.seq, fields.ack, fields.ack_bits);
            self.pending.push(PendingPacket { packet: kept, last_sent_at: now, resends: 0 });
        }
        fields
    }

    /// Reads the ack fields and records the seq. It returns false for a duplicate.
    pub fn on_receive(&mut self, packet: &Packet) -> bool {
        self.acknowledge(packet.ack, packet.ack_bits);
        let is_reliable = packet.flags & FLAG_RELIABLE != 0;
        if is_reliable {
            self.ack_pending = true;
        }
        let is_new = self.record(packet.seq);
        if is_reliable && is_far_behind(self.highest, packet.seq) {
            self.explicit_acks.push(packet.seq);
        }
        is_new
    }

    /// Removes one packet from the resend queue. An explicit ack event calls it.
    pub fn release(&mut self, seq: u32) {
        self.pending.retain(|entry| entry.packet.seq != seq);
    }

    /// Returns the packets to resend and tells if an ack event is due or the session is dead.
    pub fn poll(&mut self, now: i64) -> PollResult {
        let mut result = PollResult { explicit_acks: std::mem::take(&mut self.explicit_acks), ..PollResult::default() };
        let (ack, ack_bits) = (self.highest, self.ack_bits());
        for entry in &mut self.pending {
            if now - entry.last_sent_at < RETRANSMIT_INTERVAL {
                continue;
            }
            if entry.resends >= RETRANSMIT_ATTEMPTS {
                return PollResult { expired: true, ..PollResult::default() };
            }
            entry.resends += 1;
            entry.last_sent_at = now;
            (entry.packet.ack, entry.packet.ack_bits) = (ack, ack_bits);
            result.resends.push(entry.packet.clone());
        }
        if !result.resends.is_empty() {
            self.mark_sent(now);
        }
        result.send_ack = self.ack_pending && now - self.last_sent_at >= ACK_DELAY;
        result
    }

    fn mark_sent(&mut self, now: i64) {
        self.last_sent_at = now;
        self.ack_pending = false;
    }

    fn ack_bits(&self) -> u32 {
        (self.window >> 1) as u32
    }

    fn acknowledge(&mut self, ack: u32, ack_bits: u32) {
        self.pending.retain(|entry| !covers(ack, ack_bits, entry.packet.seq));
    }

    /// Returns false when `seq` was seen before or is older than the receive window.
    fn record(&mut self, seq: u32) -> bool {
        if seq == 0 {
            return true;
        }
        if self.highest == 0 {
            (self.highest, self.window) = (seq, 1);
            return true;
        }
        let ahead = seq.wrapping_sub(self.highest) as i32;
        if ahead > 0 {
            self.advance(seq, ahead as u32);
            return true;
        }
        let age = self.highest.wrapping_sub(seq);
        if age >= RECEIVE_WINDOW_SIZE || self.window & (1 << age) != 0 {
            return false;
        }
        self.window |= 1 << age;
        true
    }

    fn advance(&mut self, seq: u32, shift: u32) {
        self.highest = seq;
        self.window = if shift >= RECEIVE_WINDOW_SIZE { 1 } else { (self.window << shift) | 1 };
    }
}

/// True when `ack_bits` can no longer name `seq`.
fn is_far_behind(highest: u32, seq: u32) -> bool {
    highest.wrapping_sub(seq) as i32 > ACK_BITS_COUNT as i32
}

/// True when `seq` is the ack itself or one of the 32 packets before it that `ack_bits` marks.
fn covers(ack: u32, ack_bits: u32, seq: u32) -> bool {
    let behind = ack.wrapping_sub(seq);
    if behind == 0 {
        return true;
    }
    behind <= ACK_BITS_COUNT && (ack_bits >> (behind - 1)) & 1 == 1
}
