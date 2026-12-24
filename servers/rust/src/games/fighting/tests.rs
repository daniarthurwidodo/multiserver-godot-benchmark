use super::*;
use crate::games::room::tests_support::RecordingOutput;

const FIRST: u32 = 10;
const SECOND: u32 = 11;
const MATCH_ID: u32 = 7;
const RECV_AT: i64 = 4242;
const CLIENT_TIME: u64 = 99;

struct Fixture {
    fighting: Fighting,
    output: Arc<RecordingOutput>,
    collector: Arc<Collector>,
}

impl Fixture {
    /// A match with both players joined. The match start packets are cleared.
    fn started() -> Fixture {
        let mut fixture = Fixture::empty();
        fixture.fighting.on_join(FIRST);
        fixture.fighting.on_join(SECOND);
        fixture.output.sent.lock().unwrap().clear();
        fixture
    }

    fn empty() -> Fixture {
        let output = Arc::new(RecordingOutput::default());
        let collector = Arc::new(Collector::new("rust", "fighting"));
        let fighting = Fighting::new(output.clone(), collector.clone(), MATCH_ID);
        Fixture { fighting, output, collector }
    }

    fn receive(&mut self, player: u32, packet: Packet) {
        self.fighting.on_packet(player, packet, RECV_AT);
    }

    fn sent(&self) -> Vec<(u32, Packet, i64)> {
        std::mem::take(&mut *self.output.sent.lock().unwrap())
    }

    fn rejected_count(&self) -> usize {
        self.output.rejected.lock().unwrap().len()
    }

    fn desyncs(&self) -> u64 {
        self.collector.flush().desyncs
    }
}

fn input_packet(count: u8) -> Packet {
    let mut payload = 100u32.to_le_bytes().to_vec();
    payload.push(count);
    payload.extend((0..count).flat_map(|index| [index, 0]));
    Packet::new(MessageType::Input, CLIENT_TIME, payload)
}

fn checksum_packet(frame: u32, hash: u32) -> Packet {
    let mut payload = vec![EVENT_CHECKSUM];
    payload.extend_from_slice(&frame.to_le_bytes());
    payload.extend_from_slice(&hash.to_le_bytes());
    let mut packet = Packet::new(MessageType::Event, CLIENT_TIME, payload);
    packet.flags = FLAG_RELIABLE;
    packet
}

fn result_packet(winner: u8, frame: u32, hash: u32) -> Packet {
    let mut payload = vec![winner];
    payload.extend_from_slice(&frame.to_le_bytes());
    payload.extend_from_slice(&hash.to_le_bytes());
    let mut packet = Packet::new(MessageType::Result, CLIENT_TIME, payload);
    packet.flags = FLAG_RELIABLE;
    packet
}

fn event_with(payload: Vec<u8>) -> Packet {
    Packet::new(MessageType::Event, CLIENT_TIME, payload)
}

#[test]
fn match_start_goes_to_both_players_only_after_the_second_join() {
    let mut fixture = Fixture::empty();
    fixture.fighting.on_join(FIRST);
    assert!(fixture.sent().is_empty());
    fixture.fighting.on_join(SECOND);
    let sent = fixture.sent();
    assert_eq!(sent.len(), 2);
    let seed = MATCH_ID ^ XORSHIFT32_SEED;
    for (slot, (player, packet, _)) in sent.iter().enumerate() {
        assert_eq!(*player, [FIRST, SECOND][slot]);
        assert_eq!((packet.msg_type, packet.flags), (MessageType::Event, FLAG_RELIABLE));
        let mut want = vec![EVENT_MATCH_START, slot as u8];
        want.extend_from_slice(&seed.to_le_bytes());
        assert_eq!(packet.payload, want);
    }
}

#[test]
fn a_third_join_does_not_start_another_match() {
    let mut fixture = Fixture::started();
    fixture.fighting.on_join(12);
    assert!(fixture.sent().is_empty());
}

#[test]
fn input_goes_to_the_other_player_only_and_keeps_payload_and_client_time() {
    let mut fixture = Fixture::started();
    let input = input_packet(3);
    fixture.receive(FIRST, input.clone());
    let sent = fixture.sent();
    assert_eq!(sent.len(), 1);
    let (player, packet, recv_at) = &sent[0];
    assert_eq!((*player, *recv_at, packet.client_time, packet.flags), (SECOND, RECV_AT, CLIENT_TIME, 0));
    assert_eq!((packet.msg_type, &packet.payload), (MessageType::Input, &input.payload));
    fixture.receive(SECOND, input_packet(1));
    assert_eq!(fixture.sent()[0].0, FIRST);
}

#[test]
fn an_invalid_input_is_dropped_with_one_error() {
    let mut fixture = Fixture::started();
    let mut too_short = input_packet(1);
    too_short.payload.truncate(INPUT_MIN_BYTES - 1);
    let mut zero_count = input_packet(1);
    zero_count.payload[U32_BYTES] = 0;
    let mut high_count = input_packet(4);
    high_count.payload[U32_BYTES] = 5;
    let mut wrong_length = input_packet(2);
    wrong_length.payload.push(0);
    for (index, packet) in [too_short, zero_count, high_count, wrong_length].into_iter().enumerate() {
        fixture.receive(FIRST, packet);
        assert_eq!(fixture.rejected_count(), index + 1);
    }
    assert!(fixture.sent().is_empty());
}

#[test]
fn every_valid_count_from_one_to_four_is_relayed() {
    let mut fixture = Fixture::started();
    for count in 1..=INPUT_REDUNDANCY_MAX as u8 {
        fixture.receive(FIRST, input_packet(count));
    }
    assert_eq!(fixture.sent().len(), INPUT_REDUNDANCY_MAX);
    assert_eq!(fixture.rejected_count(), 0);
}

#[test]
fn an_input_to_a_player_that_left_is_not_sent_and_is_not_an_error() {
    let mut fixture = Fixture::started();
    fixture.fighting.on_leave(SECOND);
    fixture.receive(FIRST, input_packet(1));
    assert!(fixture.sent().is_empty());
    assert_eq!(fixture.rejected_count(), 0);
}

#[test]
fn equal_checksums_are_forgotten_without_a_desync() {
    let mut fixture = Fixture::started();
    fixture.receive(FIRST, checksum_packet(59, 0xAA));
    fixture.receive(SECOND, checksum_packet(59, 0xAA));
    assert!(fixture.sent().is_empty());
    assert_eq!(fixture.desyncs(), 0);
    assert!(fixture.fighting.waiting.is_empty());
}

#[test]
fn different_checksums_count_one_desync_and_tell_both_players() {
    let mut fixture = Fixture::started();
    fixture.receive(FIRST, checksum_packet(119, 1));
    fixture.receive(SECOND, checksum_packet(119, 2));
    let sent = fixture.sent();
    assert_eq!(sent.iter().map(|(player, _, _)| *player).collect::<Vec<_>>(), vec![FIRST, SECOND]);
    for (_, packet, recv_at) in &sent {
        let mut want = vec![EVENT_DESYNC];
        want.extend_from_slice(&119u32.to_le_bytes());
        assert_eq!((packet.flags, &packet.payload, packet.client_time, *recv_at), (FLAG_RELIABLE, &want, CLIENT_TIME, RECV_AT));
    }
    assert_eq!(fixture.desyncs(), 1);
}

#[test]
fn the_waiting_list_is_bounded_and_drops_the_oldest_frame() {
    let mut fixture = Fixture::started();
    for frame in 0..=MAX_WAITING_FRAMES as u32 {
        fixture.receive(FIRST, checksum_packet(frame, 1));
    }
    assert_eq!(fixture.fighting.waiting.len(), MAX_WAITING_FRAMES);
    fixture.receive(SECOND, checksum_packet(0, 99));
    assert_eq!(fixture.desyncs(), 0, "frame 0 was dropped, so nothing to compare");
    fixture.receive(SECOND, checksum_packet(MAX_WAITING_FRAMES as u32, 99));
    assert_eq!(fixture.desyncs(), 1);
}

#[test]
fn a_repeated_checksum_of_the_same_player_does_not_compare_with_itself() {
    let mut fixture = Fixture::started();
    fixture.receive(FIRST, checksum_packet(59, 1));
    fixture.receive(FIRST, checksum_packet(59, 2));
    assert_eq!(fixture.desyncs(), 0);
    assert_eq!(fixture.fighting.waiting.len(), 1);
}

#[test]
fn an_invalid_checksum_and_bad_events_are_rejected() {
    let mut fixture = Fixture::started();
    let mut short_checksum = checksum_packet(1, 1);
    short_checksum.payload.pop();
    let cases = [
        short_checksum,
        event_with(Vec::new()),
        event_with(vec![EVENT_MATCH_START, 0, 0, 0, 0, 0]),
        event_with(vec![EVENT_DESYNC, 0, 0, 0, 0]),
        event_with(vec![99]),
    ];
    for (index, packet) in cases.into_iter().enumerate() {
        fixture.receive(FIRST, packet);
        assert_eq!(fixture.rejected_count(), index + 1);
    }
    assert!(fixture.sent().is_empty());
}

#[test]
fn an_ack_event_is_ignored() {
    let mut fixture = Fixture::started();
    fixture.receive(FIRST, event_with(vec![EVENT_ACK]));
    assert!(fixture.sent().is_empty());
    assert_eq!(fixture.rejected_count(), 0);
}

#[test]
fn equal_results_answer_both_players_with_status_zero() {
    let mut fixture = Fixture::started();
    fixture.receive(FIRST, result_packet(1, 3600, 0xBEEF));
    assert!(fixture.sent().is_empty(), "wait for the second result");
    fixture.receive(SECOND, result_packet(1, 3600, 0xBEEF));
    let sent = fixture.sent();
    assert_eq!(sent.len(), 2);
    for (_, packet, _) in &sent {
        assert_eq!((packet.msg_type, packet.flags), (MessageType::Result, FLAG_RELIABLE));
        assert_eq!(packet.payload, [vec![RESULT_SAME], result_packet(1, 3600, 0xBEEF).payload].concat());
    }
    assert_eq!(fixture.desyncs(), 0);
}

#[test]
fn different_results_count_one_desync_and_send_the_first_players_fields() {
    let mut fixture = Fixture::started();
    fixture.receive(SECOND, result_packet(0, 100, 1));
    fixture.receive(FIRST, result_packet(1, 200, 2));
    let sent = fixture.sent();
    assert_eq!(sent.len(), 2);
    // The first player is slot 0, even when its result arrives second.
    let want = [vec![RESULT_DIFFERENT], result_packet(1, 200, 2).payload].concat();
    assert!(sent.iter().all(|(_, packet, _)| packet.payload == want));
    assert_eq!(fixture.desyncs(), 1);
}

#[test]
fn the_result_is_answered_once() {
    let mut fixture = Fixture::started();
    fixture.receive(FIRST, result_packet(1, 1, 1));
    fixture.receive(SECOND, result_packet(1, 1, 1));
    fixture.sent();
    fixture.receive(SECOND, result_packet(1, 1, 1));
    fixture.receive(FIRST, result_packet(0, 9, 9));
    assert!(fixture.sent().is_empty());
}

#[test]
fn a_malformed_result_is_rejected() {
    let mut fixture = Fixture::started();
    let mut result = result_packet(1, 1, 1);
    result.payload.pop();
    fixture.receive(FIRST, result);
    assert_eq!(fixture.rejected_count(), 1);
}

#[test]
fn packets_from_an_unknown_player_and_other_types_are_ignored() {
    let mut fixture = Fixture::started();
    fixture.receive(404, input_packet(1));
    fixture.receive(FIRST, Packet::new(MessageType::Ping, 1, vec![1, 2, 3, 4]));
    assert!(fixture.sent().is_empty());
    assert_eq!(fixture.rejected_count(), 0);
}
