import struct
import unittest

from mpbench.games import Fighting
from mpbench.protocol import Packet, constants
from tests.fakes import FakeOutput

FIRST, SECOND, THIRD = 11, 22, 33
RECV_AT = 4_000
CLIENT_TIME = 99
FRAME = 59
HASH = 0xAABBCCDD
MAX_WAITING_FRAMES = 8
RELIABLE = constants.FLAG_RELIABLE


class FakeDesyncs:
    def __init__(self):
        self.count = 0

    def add_desync(self):
        self.count += 1


def input_payload(frame, count, extra=b""):
    return struct.pack("<IB", frame, count) + bytes(2 * count) + extra


def checksum_packet(frame, checksum):
    payload = struct.pack("<BII", constants.EVENT_CHECKSUM, frame, checksum)
    return Packet(message_type=constants.TYPE_EVENT, flags=RELIABLE, client_time=CLIENT_TIME, payload=payload)


def result_packet(winner, frame, checksum):
    payload = struct.pack("<BII", winner, frame, checksum)
    return Packet(message_type=constants.TYPE_RESULT, flags=RELIABLE, client_time=CLIENT_TIME, payload=payload)


def input_packet(payload):
    return Packet(message_type=constants.TYPE_INPUT, client_time=CLIENT_TIME, payload=payload)


class FightingTest(unittest.TestCase):
    def setUp(self):
        self.output = FakeOutput()
        self.desyncs = FakeDesyncs()
        self.game = Fighting(self.output, self.desyncs, 1)
        self.game.on_join(FIRST)
        self.game.on_join(SECOND)

    def sent_to(self, player):
        return [item for item in self.output.sent if item[0] == player]

    def test_match_start_goes_to_both_players_only_after_the_second_join(self):
        output = FakeOutput()
        game = Fighting(output, FakeDesyncs(), 7)
        game.on_join(FIRST)
        self.assertEqual(output.sent, [])
        game.on_join(SECOND)
        game.on_join(THIRD)
        seed = (7 ^ constants.XORSHIFT32_SEED) & constants.UINT32_MASK
        expected = [
            (FIRST, constants.TYPE_EVENT, 0, struct.pack("<BBI", constants.EVENT_MATCH_START, 0, seed), 0),
            (SECOND, constants.TYPE_EVENT, 0, struct.pack("<BBI", constants.EVENT_MATCH_START, 1, seed), 0),
        ]
        self.assertEqual(output.sent, expected)
        self.assertEqual(output.flags, [RELIABLE, RELIABLE])

    def test_seed_is_the_match_id_xor_the_xorshift_seed(self):
        self.assertEqual(struct.unpack("<BBI", self.output.sent[0][3])[2], 1 ^ 2463534242)

    def test_input_goes_to_the_other_player_only_with_payload_and_client_time_unchanged(self):
        self.output.clear()
        payload = input_payload(10, 3)
        self.game.on_packet(FIRST, input_packet(payload), RECV_AT)
        self.assertEqual(self.output.sent, [(SECOND, constants.TYPE_INPUT, CLIENT_TIME, payload, RECV_AT)])
        self.game.on_packet(SECOND, input_packet(payload), RECV_AT)
        self.assertEqual(self.output.receivers()[-1], FIRST)

    def test_invalid_input_is_dropped_with_one_error_each(self):
        self.output.clear()
        invalid = [
            input_payload(1, 1)[:6],
            input_payload(1, 0, b"\x00\x00"),
            struct.pack("<IB", 4, 5) + bytes(10),
            input_payload(2, 1, b"\x00\x00"),
            bytearray(input_payload(3, 1)),
        ]
        invalid[-1][4] = 3
        for payload in invalid:
            self.game.on_packet(FIRST, input_packet(bytes(payload)), RECV_AT)
        self.assertEqual((self.output.sent, len(self.output.reasons)), ([], len(invalid)))

    def test_input_to_a_player_that_left_is_not_sent_and_is_not_an_error(self):
        self.output.clear()
        self.game.on_leave(SECOND)
        self.game.on_packet(FIRST, input_packet(input_payload(1, 1)), RECV_AT)
        self.assertEqual((self.output.sent, self.output.reasons), ([], []))

    def test_equal_checksums_are_forgotten_without_desync(self):
        self.output.clear()
        self.game.on_packet(FIRST, checksum_packet(FRAME, HASH), RECV_AT)
        self.game.on_packet(SECOND, checksum_packet(FRAME, HASH), RECV_AT)
        self.assertEqual((self.desyncs.count, self.output.sent), (0, []))
        self.game.on_packet(FIRST, checksum_packet(FRAME, HASH + 1), RECV_AT)
        self.game.on_packet(SECOND, checksum_packet(FRAME, HASH + 1), RECV_AT)
        self.assertEqual(self.desyncs.count, 0)

    def test_different_checksums_count_one_desync_and_tell_both_players(self):
        self.output.clear()
        self.game.on_packet(SECOND, checksum_packet(FRAME, HASH), RECV_AT)
        self.game.on_packet(FIRST, checksum_packet(FRAME, HASH + 1), RECV_AT)
        payload = struct.pack("<BI", constants.EVENT_DESYNC, FRAME)
        expected = [(SECOND, constants.TYPE_EVENT, CLIENT_TIME, payload, RECV_AT),
                    (FIRST, constants.TYPE_EVENT, CLIENT_TIME, payload, RECV_AT)]
        self.assertEqual((self.desyncs.count, sorted(self.output.sent)), (1, sorted(expected)))
        self.assertEqual(self.output.flags, [RELIABLE, RELIABLE])

    def test_waiting_checksum_list_is_bounded_and_drops_the_oldest_frame(self):
        self.output.clear()
        for frame in range(MAX_WAITING_FRAMES + 1):
            self.game.on_packet(FIRST, checksum_packet(frame, HASH), RECV_AT)
        self.game.on_packet(SECOND, checksum_packet(0, HASH + 1), RECV_AT)
        self.assertEqual(self.desyncs.count, 0)
        self.game.on_packet(SECOND, checksum_packet(2, HASH + 1), RECV_AT)
        self.assertEqual(self.desyncs.count, 1)

    def test_repeated_checksum_of_the_same_player_does_not_compare_with_itself(self):
        self.output.clear()
        self.game.on_packet(FIRST, checksum_packet(FRAME, HASH), RECV_AT)
        self.game.on_packet(FIRST, checksum_packet(FRAME, HASH + 1), RECV_AT)
        self.assertEqual((self.desyncs.count, self.output.sent), (0, []))

    def test_invalid_checksum_and_events_are_rejected(self):
        events = [
            Packet(message_type=constants.TYPE_EVENT, payload=b""),
            Packet(message_type=constants.TYPE_EVENT, payload=bytes([constants.EVENT_CHECKSUM, 1])),
            Packet(message_type=constants.TYPE_EVENT, payload=bytes([constants.EVENT_DESYNC, 0, 0, 0, 0])),
            Packet(message_type=constants.TYPE_EVENT, payload=bytes([99])),
        ]
        for event in events:
            self.game.on_packet(FIRST, event, RECV_AT)
        self.assertEqual(len(self.output.reasons), len(events))

    def test_ack_event_is_ignored(self):
        self.output.clear()
        self.game.on_packet(FIRST, Packet(message_type=constants.TYPE_EVENT, payload=bytes([constants.EVENT_ACK])), RECV_AT)
        self.assertEqual((self.output.sent, self.output.reasons), ([], []))

    def test_equal_results_answer_both_players_with_status_zero(self):
        self.output.clear()
        self.game.on_packet(FIRST, result_packet(1, 600, HASH), RECV_AT)
        self.assertEqual(self.output.sent, [])
        self.game.on_packet(SECOND, result_packet(1, 600, HASH), RECV_AT)
        reply = bytes([0]) + struct.pack("<BII", 1, 600, HASH)
        self.assertEqual([(item[0], item[1], item[3]) for item in self.output.sent],
                         [(FIRST, constants.TYPE_RESULT, reply), (SECOND, constants.TYPE_RESULT, reply)])
        self.assertEqual((self.desyncs.count, self.output.flags), (0, [RELIABLE, RELIABLE]))

    def test_different_results_count_a_desync_and_send_the_first_players_fields(self):
        self.output.clear()
        self.game.on_packet(SECOND, result_packet(0, 601, HASH + 1), RECV_AT)
        self.game.on_packet(FIRST, result_packet(1, 600, HASH), RECV_AT)
        reply = bytes([1]) + struct.pack("<BII", 1, 600, HASH)
        self.assertEqual({item[3] for item in self.output.sent}, {reply})
        self.assertEqual(self.desyncs.count, 1)

    def test_result_is_answered_once_and_a_bad_result_is_rejected(self):
        self.output.clear()
        for player in (FIRST, SECOND, FIRST, SECOND):
            self.game.on_packet(player, result_packet(1, 600, HASH), RECV_AT)
        self.assertEqual(len(self.output.sent), 2)
        self.game.on_packet(FIRST, Packet(message_type=constants.TYPE_RESULT, payload=b"short"), RECV_AT)
        self.assertEqual(len(self.output.reasons), 1)

    def test_packets_from_an_unknown_player_are_ignored(self):
        self.output.clear()
        self.game.on_packet(THIRD, input_packet(input_payload(1, 1)), RECV_AT)
        self.game.on_packet(FIRST, Packet(message_type=constants.TYPE_PING, payload=b"abcd"), RECV_AT)
        self.assertEqual((self.output.sent, self.output.reasons), ([], []))


if __name__ == "__main__":
    unittest.main()
