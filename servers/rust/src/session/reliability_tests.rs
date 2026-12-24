use crate::protocol::{MessageType, Packet, ACK_DELAY_MS, FLAG_RELIABLE, RETRANSMIT_ATTEMPTS, RETRANSMIT_MS};
use crate::session::reliability::Reliability;

const MS: i64 = 1_000_000;
const START: i64 = 1_000 * MS;

fn reliable_packet() -> Packet {
    let mut packet = Packet::new(MessageType::Event, 0, vec![1]);
    packet.flags = FLAG_RELIABLE;
    packet
}

fn plain_packet() -> Packet {
    Packet::new(MessageType::Input, 0, vec![1])
}

fn incoming(seq: u32, flags: u8) -> Packet {
    let mut packet = Packet::new(MessageType::Event, 0, vec![1]);
    (packet.seq, packet.flags) = (seq, flags);
    packet
}

fn incoming_with_ack(seq: u32, ack: u32, ack_bits: u32) -> Packet {
    let mut packet = incoming(seq, 0);
    (packet.ack, packet.ack_bits) = (ack, ack_bits);
    packet
}

fn state() -> Reliability {
    Reliability::new(START)
}

#[test]
fn stamp_numbers_packets_from_one() {
    let mut state = state();
    let seqs: Vec<u32> = (0..3).map(|_| state.stamp(&plain_packet(), START).seq).collect();
    assert_eq!(seqs, vec![1, 2, 3]);
}

#[test]
fn ack_is_zero_before_any_packet_arrives() {
    let fields = state().stamp(&plain_packet(), START);
    assert_eq!((fields.ack, fields.ack_bits), (0, 0));
}

#[test]
fn stamp_fills_ack_and_ack_bits_from_received_packets() {
    let mut state = state();
    for seq in [1, 2, 4] {
        assert!(state.on_receive(&incoming(seq, 0)));
    }
    let fields = state.stamp(&plain_packet(), START);
    // ack = 4. Bit 0 = seq 3 (missing). Bit 1 = seq 2. Bit 2 = seq 1.
    assert_eq!((fields.ack, fields.ack_bits), (4, 0b110));
}

#[test]
fn a_duplicate_is_dropped() {
    let mut state = state();
    assert!(state.on_receive(&incoming(5, FLAG_RELIABLE)));
    assert!(!state.on_receive(&incoming(5, FLAG_RELIABLE)));
}

#[test]
fn an_out_of_order_packet_inside_the_window_is_new_once() {
    let mut state = state();
    assert!(state.on_receive(&incoming(10, 0)));
    assert!(state.on_receive(&incoming(7, 0)));
    assert!(!state.on_receive(&incoming(7, 0)));
}

#[test]
fn window_edges_are_63_new_and_64_old() {
    let mut state = state();
    assert!(state.on_receive(&incoming(100, 0)));
    assert!(state.on_receive(&incoming(37, 0)), "age 63 is inside the window");
    assert!(!state.on_receive(&incoming(36, 0)), "age 64 is a duplicate");
    assert!(!state.on_receive(&incoming(1, 0)));
}

#[test]
fn a_big_jump_forgets_the_old_window() {
    let mut state = state();
    assert!(state.on_receive(&incoming(10, 0)));
    assert!(state.on_receive(&incoming(10 + 64, 0)));
    assert!(!state.on_receive(&incoming(10, 0)), "age 64 is out of the window");
    let fields = state.stamp(&plain_packet(), START);
    assert_eq!((fields.ack, fields.ack_bits), (74, 0));
}

#[test]
fn a_reliable_packet_is_resent_every_interval_with_the_same_seq() {
    let mut state = state();
    let seq = state.stamp(&reliable_packet(), START).seq;
    assert!(state.poll(START + (RETRANSMIT_MS - 1) * MS).resends.is_empty());
    for round in 1..=3 {
        let result = state.poll(START + round * RETRANSMIT_MS * MS);
        assert_eq!(result.resends.len(), 1, "round {round}");
        assert_eq!(result.resends[0].seq, seq);
        assert!(state.poll(START + round * RETRANSMIT_MS * MS + 1).resends.is_empty());
    }
}

#[test]
fn an_unreliable_packet_is_never_resent() {
    let mut state = state();
    state.stamp(&plain_packet(), START);
    let result = state.poll(START + 10 * RETRANSMIT_MS * MS);
    assert!(result.resends.is_empty() && !result.expired);
}

#[test]
fn the_ack_field_stops_the_resend() {
    let mut state = state();
    let seq = state.stamp(&reliable_packet(), START).seq;
    state.on_receive(&incoming_with_ack(1, seq, 0));
    assert!(state.poll(START + RETRANSMIT_MS * MS).resends.is_empty());
}

#[test]
fn ack_bits_stop_the_resend_of_an_earlier_packet() {
    let mut state = state();
    let first = state.stamp(&reliable_packet(), START).seq;
    let second = state.stamp(&reliable_packet(), START).seq;
    // ack = second. Bit 0 names seq `second - 1` = first.
    state.on_receive(&incoming_with_ack(1, second, 0b1));
    assert!(state.poll(START + RETRANSMIT_MS * MS).resends.is_empty(), "first {first} is acked");
}

#[test]
fn ack_bits_do_not_cover_a_packet_more_than_32_below_the_ack() {
    let mut state = state();
    let old = state.stamp(&reliable_packet(), START).seq;
    state.on_receive(&incoming_with_ack(1, old + 33, u32::MAX));
    assert_eq!(state.poll(START + RETRANSMIT_MS * MS).resends.len(), 1);
}

#[test]
fn a_resend_carries_the_current_ack_fields() {
    let mut state = state();
    state.stamp(&reliable_packet(), START);
    state.on_receive(&incoming(8, 0));
    let resend = state.poll(START + RETRANSMIT_MS * MS).resends.remove(0);
    assert_eq!((resend.ack, resend.ack_bits), (8, 0));
}

#[test]
fn the_session_expires_after_all_resends_without_an_ack() {
    let mut state = state();
    state.stamp(&reliable_packet(), START);
    for round in 1..=i64::from(RETRANSMIT_ATTEMPTS) {
        let result = state.poll(START + round * RETRANSMIT_MS * MS);
        assert_eq!((result.resends.len(), result.expired), (1, false), "resend {round}");
    }
    let last = state.poll(START + (i64::from(RETRANSMIT_ATTEMPTS) + 1) * RETRANSMIT_MS * MS);
    assert!(last.expired);
}

#[test]
fn an_ack_event_is_due_after_the_delay_when_nothing_was_sent() {
    let mut state = state();
    state.on_receive(&incoming(1, FLAG_RELIABLE));
    assert!(!state.poll(START + (ACK_DELAY_MS - 1) * MS).send_ack);
    assert!(state.poll(START + ACK_DELAY_MS * MS).send_ack);
}

#[test]
fn an_ack_event_is_not_due_for_an_unreliable_packet_or_after_any_packet_was_sent() {
    let mut state = state();
    state.on_receive(&incoming(1, 0));
    assert!(!state.poll(START + 5 * ACK_DELAY_MS * MS).send_ack);
    state.on_receive(&incoming(2, FLAG_RELIABLE));
    state.stamp(&plain_packet(), START + 5 * ACK_DELAY_MS * MS);
    assert!(!state.poll(START + 6 * ACK_DELAY_MS * MS).send_ack);
}

#[test]
fn a_duplicate_reliable_packet_starts_the_ack_again() {
    let mut state = state();
    state.on_receive(&incoming(1, FLAG_RELIABLE));
    state.stamp(&plain_packet(), START);
    assert!(!state.poll(START + ACK_DELAY_MS * MS).send_ack);
    assert!(!state.on_receive(&incoming(1, FLAG_RELIABLE)));
    assert!(state.poll(START + 2 * ACK_DELAY_MS * MS).send_ack);
}

#[test]
fn a_reliable_packet_more_than_32_below_the_highest_gets_an_explicit_ack_once() {
    let mut state = state();
    state.on_receive(&incoming(100, 0));
    state.on_receive(&incoming(60, FLAG_RELIABLE));
    assert_eq!(state.poll(START).explicit_acks, vec![60]);
    assert!(state.poll(START).explicit_acks.is_empty());
}

#[test]
fn a_late_duplicate_gets_an_explicit_ack_too() {
    let mut state = state();
    state.on_receive(&incoming(60, FLAG_RELIABLE));
    state.on_receive(&incoming(100, 0));
    assert!(state.poll(START).explicit_acks.is_empty());
    assert!(!state.on_receive(&incoming(60, FLAG_RELIABLE)));
    assert_eq!(state.poll(START).explicit_acks, vec![60]);
}

#[test]
fn packets_that_ack_bits_can_name_get_no_explicit_ack() {
    let mut state = state();
    state.on_receive(&incoming(100, 0));
    state.on_receive(&incoming(68, FLAG_RELIABLE));
    state.on_receive(&incoming(67, 0));
    assert!(state.poll(START).explicit_acks.is_empty());
}

#[test]
fn release_removes_one_packet_from_the_resend_queue() {
    let mut state = state();
    let first = state.stamp(&reliable_packet(), START).seq;
    let second = state.stamp(&reliable_packet(), START).seq;
    state.release(first);
    let resends = state.poll(START + RETRANSMIT_MS * MS).resends;
    assert_eq!(resends.iter().map(|packet| packet.seq).collect::<Vec<_>>(), vec![second]);
}
