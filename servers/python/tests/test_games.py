import unittest

from mpbench.games import Echo, Room
from mpbench.protocol import Packet, constants
from tests.fakes import FakeOutput

CLIENT_TIME = 777
RECV_AT = 5_000
FIRST, SECOND, THIRD = 1, 2, 3


def ping(payload):
    return Packet(message_type=constants.TYPE_PING, client_time=CLIENT_TIME, payload=payload)


def make_room(*players):
    output = FakeOutput()
    room = Room(output)
    for player in players:
        room.on_join(player)
    return room, output


class EchoTest(unittest.TestCase):
    def test_ping_is_sent_back_unchanged(self):
        output = FakeOutput()
        Echo(output).on_packet(FIRST, ping(b"abc"), RECV_AT)
        self.assertEqual(output.sent, [(FIRST, constants.TYPE_PING, CLIENT_TIME, b"abc", RECV_AT)])

    def test_other_types_get_no_reply(self):
        output = FakeOutput()
        Echo(output).on_packet(FIRST, Packet(message_type=constants.TYPE_INPUT), RECV_AT)
        self.assertEqual(output.sent, [])


class RoomTest(unittest.TestCase):
    def test_every_member_gets_the_ping_in_join_order_including_the_sender(self):
        room, output = make_room(FIRST, SECOND, THIRD)
        payload = bytes([0, 0, 0, SECOND, 9, 9])
        room.on_packet(SECOND, ping(payload), RECV_AT)
        self.assertEqual(output.receivers(), [FIRST, SECOND, THIRD])
        for _, message_type, client_time, sent_payload, recv_at in output.sent:
            self.assertEqual((message_type, client_time, sent_payload, recv_at),
                             (constants.TYPE_PING, CLIENT_TIME, payload, RECV_AT))

    def test_short_payload_is_dropped_and_rejected_once(self):
        room, output = make_room(FIRST, SECOND)
        room.on_packet(FIRST, ping(bytes(constants.ROOM_SENDER_BYTES - 1)), RECV_AT)
        self.assertEqual((output.sent, len(output.reasons)), ([], 1))

    def test_payload_of_exactly_the_sender_bytes_is_delivered(self):
        room, output = make_room(FIRST)
        room.on_packet(FIRST, ping(bytes(constants.ROOM_SENDER_BYTES)), RECV_AT)
        self.assertEqual((len(output.sent), output.reasons), (1, []))

    def test_packets_that_are_not_pings_are_ignored(self):
        room, output = make_room(FIRST)
        room.on_packet(FIRST, Packet(message_type=constants.TYPE_WELCOME, payload=bytes(8)), RECV_AT)
        self.assertEqual((output.sent, output.reasons), ([], []))

    def test_player_that_left_gets_nothing(self):
        room, output = make_room(FIRST, SECOND, THIRD)
        room.on_leave(SECOND)
        room.on_leave(SECOND)
        room.on_packet(FIRST, ping(bytes(constants.ROOM_SENDER_BYTES)), RECV_AT)
        self.assertEqual(output.receivers(), [FIRST, THIRD])


if __name__ == "__main__":
    unittest.main()
