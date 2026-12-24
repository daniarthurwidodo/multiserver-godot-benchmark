import unittest

from mpbench.protocol import constants, decode
from mpbench.session import Manager, ManagerOptions
from mpbench.transport import now
from tests.fakes import FakeConn, FakeListener, join_wire, make_collector, wire

NO_RECV_TIME = 0
UNKNOWN_SESSION = 9999
SMALL_LIMIT = 1
SECONDS_TO_NANOS = 1_000_000_000
IDLE_SECONDS = 31
PING_PAYLOAD = bytes(8)


class ManagerTest(unittest.TestCase):
    def setUp(self):
        self.collector = make_collector()
        self.manager = Manager(constants.SCENARIO_ECHO, self.collector)
        self.listener = FakeListener()
        self.manager.set_listener(self.listener)

    def errors(self):
        return self.collector.flush()["errors"]

    def join(self, conn):
        self.manager.on_packet(conn, join_wire(constants.SCENARIO_ECHO), now())
        return decode(conn.sent[-1])

    def test_join_sends_welcome_and_tells_the_listener(self):
        conn = FakeConn(1)
        welcome = self.join(conn)
        self.assertEqual(welcome.message_type, constants.TYPE_WELCOME)
        self.assertEqual((welcome.session, welcome.client_time, welcome.seq), (1, 123, 1))
        self.assertEqual(self.listener.joins, [welcome.session])

    def test_second_join_from_same_peer_repeats_welcome_without_new_session(self):
        conn = FakeConn(1)
        first = self.join(conn)
        second = self.join(conn)
        self.assertEqual(second.session, first.session)
        self.assertEqual(second.seq, first.seq + 1)
        self.assertEqual(self.listener.joins, [first.session])

    def test_join_for_another_scenario_counts_error_and_sends_nothing(self):
        conn = FakeConn(1)
        self.manager.on_packet(conn, join_wire(constants.SCENARIO_ROOM), now())
        self.assertEqual((conn.sent, self.errors(), self.listener.joins), ([], 1, []))

    def test_packet_with_unknown_session_counts_error(self):
        self.manager.on_packet(FakeConn(1), wire(constants.TYPE_PING, UNKNOWN_SESSION), now())
        self.assertEqual((self.errors(), self.listener.packets), (1, []))

    def test_packet_from_other_peer_is_rejected(self):
        welcome = self.join(FakeConn(1))
        self.manager.on_packet(FakeConn(2), wire(constants.TYPE_PING, welcome.session), now())
        self.assertEqual((self.errors(), self.listener.packets), (1, []))

    def test_valid_packet_reaches_the_listener(self):
        conn = FakeConn(1)
        welcome = self.join(conn)
        self.manager.on_packet(conn, wire(constants.TYPE_PING, welcome.session, PING_PAYLOAD), now())
        self.assertEqual((self.listener.packets, self.errors()), ([welcome.session], 0))

    def test_malformed_packets_count_one_error_each(self):
        conn = FakeConn(1)
        for data in (b"", bytes(10), bytes(constants.MAX_PACKET_BYTES + 1)):
            self.manager.on_packet(conn, data, now())
        self.assertEqual((self.errors(), conn.sent), (3, []))

    def test_close_removes_the_session_and_leaves_once(self):
        conn = FakeConn(1)
        welcome = self.join(conn)
        self.manager.on_close(conn)
        self.manager.on_close(conn)
        line = self.collector.flush()
        self.assertEqual((line["clients"], line["disconnects"]), (0, 1))
        self.assertEqual((self.listener.leaves, conn.closes), ([welcome.session], 1))

    def test_idle_session_is_removed_and_active_session_stays(self):
        idle, active = FakeConn(1), FakeConn(2)
        idle_welcome = self.join(idle)
        self.manager.on_packet(idle, wire(constants.TYPE_PING, idle_welcome.session, PING_PAYLOAD),
                               now() - IDLE_SECONDS * SECONDS_TO_NANOS)
        self.join(active)
        self.manager.remove_idle()
        self.assertEqual(self.listener.leaves, [idle_welcome.session])
        self.assertEqual(self.collector.clients, 1)

    def test_join_above_the_session_limit_is_refused(self):
        manager = Manager(constants.SCENARIO_ECHO, self.collector, ManagerOptions(max_sessions=SMALL_LIMIT))
        manager.set_listener(self.listener)
        first, second = FakeConn(1), FakeConn(2)
        manager.on_packet(first, join_wire(constants.SCENARIO_ECHO), now())
        manager.on_packet(second, join_wire(constants.SCENARIO_ECHO), now())
        manager.on_packet(first, join_wire(constants.SCENARIO_ECHO), now())
        self.assertEqual((len(first.sent), second.sent, self.errors()), (2, [], 1))

    def test_session_id_skips_zero_and_ids_in_use_after_a_wrap(self):
        first = self.join(FakeConn(1))
        self.manager._last_id = constants.UINT32_MASK - 1
        wrapped = self.join(FakeConn(2))
        skipped = self.join(FakeConn(3))
        self.assertEqual((wrapped.session, skipped.session), (constants.UINT32_MASK, first.session + 1))

    def test_send_sets_session_seq_and_a_plausible_proc_time(self):
        conn = FakeConn(1)
        welcome = self.join(conn)
        packet = decode(wire(constants.TYPE_PING, welcome.session, PING_PAYLOAD))
        self.manager.send(welcome.session, packet, now())
        reply = decode(conn.sent[-1])
        self.assertEqual((reply.session, reply.seq, reply.payload), (welcome.session, 2, PING_PAYLOAD))
        self.assertLess(reply.server_proc_us, 1_000_000)
        self.manager.send(welcome.session, packet, NO_RECV_TIME)
        self.assertEqual(decode(conn.sent[-1]).server_proc_us, 0)


if __name__ == "__main__":
    unittest.main()
