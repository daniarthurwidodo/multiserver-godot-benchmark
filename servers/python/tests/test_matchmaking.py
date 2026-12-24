import unittest

from mpbench.games import Room
from mpbench.matchmaking import Matchmaker
from mpbench.protocol import Packet, constants
from tests.fakes import FakeOutput, make_collector

ROOM_SIZE = constants.ROOM_SIZE
RECV_AT = 1


class RecordingGame:
    """Remembers the order of the players that joined."""

    def __init__(self):
        self.joined = []
        self.left = []
        self.packets = []

    def on_join(self, player):
        self.joined.append(player)

    def on_leave(self, player):
        self.left.append(player)

    def on_packet(self, player, packet, recv_at):
        self.packets.append(player)


class MatchmakerTest(unittest.TestCase):
    def setUp(self):
        self.games = []
        self.collector = make_collector()
        self.matchmaker = Matchmaker(self.make_game, ROOM_SIZE, self.collector)

    def make_game(self):
        game = RecordingGame()
        self.games.append(game)
        return game

    def join_players(self, first, last):
        for player in range(first, last + 1):
            self.matchmaker.on_join(player)

    def test_room_closes_at_room_size_and_next_player_opens_a_new_room(self):
        self.join_players(1, ROOM_SIZE + 1)
        self.assertEqual([len(game.joined) for game in self.games], [ROOM_SIZE, 1])

    def test_players_join_their_room_in_order_of_arrival(self):
        self.join_players(1, 5)
        self.assertEqual(self.games[0].joined, [1, 2, 3, 4, 5])

    def test_leaving_player_does_not_free_its_place(self):
        self.join_players(1, ROOM_SIZE)
        self.matchmaker.on_leave(1)
        self.matchmaker.on_join(ROOM_SIZE + 1)
        self.assertEqual(len(self.games), 2)

    def test_packet_goes_to_the_room_of_the_player(self):
        self.join_players(1, ROOM_SIZE + 1)
        self.matchmaker.on_packet(ROOM_SIZE + 1, Packet(), RECV_AT)
        self.assertEqual((self.games[0].packets, self.games[1].packets), ([], [ROOM_SIZE + 1]))

    def test_packet_of_unknown_player_counts_one_error(self):
        self.matchmaker.on_packet(99, Packet(), RECV_AT)
        self.assertEqual(self.collector.flush()["errors"], 1)

    def test_empty_room_stops_and_is_not_reused(self):
        self.join_players(1, 2)
        self.matchmaker.on_leave(1)
        self.matchmaker.on_leave(2)
        self.matchmaker.on_join(3)
        self.assertEqual(len(self.games), 2)
        self.assertEqual(self.games[0].left, [1, 2])

    def test_leave_of_unknown_player_is_ignored(self):
        self.matchmaker.on_leave(42)
        self.assertEqual(self.games, [])

    def test_echo_grouping_gives_each_player_its_own_match(self):
        matchmaker = Matchmaker(self.make_game, 1, self.collector)
        for player in (1, 2, 3):
            matchmaker.on_join(player)
        self.assertEqual([game.joined for game in self.games], [[1], [2], [3]])

    def test_room_game_works_behind_the_matchmaker(self):
        output = FakeOutput()
        matchmaker = Matchmaker(lambda: Room(output), ROOM_SIZE, self.collector)
        for player in (1, 2, 3):
            matchmaker.on_join(player)
        ping = Packet(message_type=constants.TYPE_PING, payload=bytes(constants.ROOM_SENDER_BYTES))
        matchmaker.on_packet(2, ping, RECV_AT)
        self.assertEqual(output.receivers(), [1, 2, 3])


if __name__ == "__main__":
    unittest.main()
