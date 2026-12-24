import unittest

from mpbench.protocol import Packet, constants, decode, encode
from mpbench.session import Manager, ManagerOptions
from tests.fakes import FakeClock, FakeConn, FakeListener, join_wire, make_collector

RELIABLE = constants.FLAG_RELIABLE
RECV_AT = 0
ACK_SEQ_BYTES = 4
HALF_ACK_DELAY_MS = constants.ACK_DELAY_MS // 2
SMALL_PAYLOAD = bytes([constants.EVENT_MATCH_START, 0, 1, 2, 3, 4])


def client_wire(session, seq, flags=0, ack=0, payload=b"\x02"):
    packet = Packet(
        message_type=constants.TYPE_EVENT, flags=flags, session=session, seq=seq, ack=ack, payload=payload
    )
    return encode(packet)


def reliable_event():
    return Packet(message_type=constants.TYPE_EVENT, flags=RELIABLE, payload=SMALL_PAYLOAD)


class ReliableSessionTest(unittest.TestCase):
    def setUp(self):
        self.clock = FakeClock()
        self.collector = make_collector()
        self.manager = Manager(constants.SCENARIO_FIGHTING, self.collector, ManagerOptions(clock=self.clock.now))
        self.listener = FakeListener()
        self.manager.set_listener(self.listener)
        self.conn = FakeConn(1, is_lossy=True)
        self.manager.on_packet(self.conn, join_wire(constants.SCENARIO_FIGHTING), self.clock.now())
        self.welcome = decode(self.conn.sent[0])
        self.session = self.welcome.session

    def line(self):
        return self.collector.flush()

    def deliver(self, wire, conn=None):
        self.manager.on_packet(conn or self.conn, wire, self.clock.now())

    def advance(self, milliseconds):
        self.clock.advance_ms(milliseconds)
        self.manager.poll_reliable()

    def sent_packets(self):
        return [decode(data) for data in self.conn.sent]

    def test_welcome_is_numbered_one_with_zero_ack_fields(self):
        self.assertEqual((self.welcome.seq, self.welcome.ack, self.welcome.ack_bits), (1, 0, 0))

    def test_reliable_send_is_resent_with_the_same_seq_and_counted(self):
        self.manager.send(self.session, reliable_event(), RECV_AT)
        sent_before = len(self.conn.sent)
        self.advance(constants.RETRANSMIT_MS)
        resent = self.sent_packets()[sent_before]
        self.assertEqual((resent.seq, resent.flags, resent.payload), (2, RELIABLE, SMALL_PAYLOAD))
        self.assertEqual(self.line()["packets_out"], 3)

    def test_ack_from_the_client_stops_the_resend(self):
        self.manager.send(self.session, reliable_event(), RECV_AT)
        self.deliver(client_wire(self.session, 1, ack=2))
        count = len(self.conn.sent)
        self.advance(constants.RETRANSMIT_MS)
        self.assertEqual(len(self.conn.sent), count)

    def test_session_ends_after_all_resends_without_ack(self):
        self.manager.send(self.session, reliable_event(), RECV_AT)
        for _ in range(constants.RETRANSMIT_ATTEMPTS + 1):
            self.advance(constants.RETRANSMIT_MS)
        line = self.line()
        self.assertEqual((line["clients"], line["disconnects"]), (0, 1))
        self.assertEqual(self.listener.leaves, [self.session])
        copies = [packet for packet in self.sent_packets() if packet.seq == 2]
        self.assertEqual(len(copies), 1 + constants.RETRANSMIT_ATTEMPTS)

    def test_duplicate_reaches_the_listener_once_and_counts_as_nothing(self):
        wire = client_wire(self.session, 1, flags=RELIABLE, payload=SMALL_PAYLOAD)
        self.deliver(wire)
        before = self.line()
        self.deliver(wire)
        after = self.line()
        self.assertEqual((before["packets_in"], after["packets_in"], after["errors"]), (2, 0, 0))
        self.assertEqual(self.listener.packets, [self.session])

    def test_ack_event_is_sent_after_the_delay_and_carries_the_ack_fields(self):
        self.deliver(client_wire(self.session, 1, flags=RELIABLE, payload=SMALL_PAYLOAD))
        count = len(self.conn.sent)
        self.advance(constants.ACK_DELAY_MS - 1)
        self.assertEqual(len(self.conn.sent), count)
        self.advance(1)
        ack_event = self.sent_packets()[count]
        self.assertEqual((ack_event.message_type, ack_event.flags, ack_event.payload),
                         (constants.TYPE_EVENT, 0, bytes([constants.EVENT_ACK])))
        self.assertEqual(ack_event.ack, 1)

    def test_ack_event_is_not_sent_when_another_packet_carried_the_ack(self):
        self.deliver(client_wire(self.session, 1, flags=RELIABLE, payload=SMALL_PAYLOAD))
        self.advance(HALF_ACK_DELAY_MS)
        self.manager.send(self.session, Packet(message_type=constants.TYPE_INPUT), RECV_AT)
        count = len(self.conn.sent)
        self.advance(HALF_ACK_DELAY_MS)
        self.assertEqual(len(self.conn.sent), count)

    def test_websocket_session_has_no_reliability_layer(self):
        ws_conn = FakeConn(2, is_lossy=False)
        self.deliver(join_wire(constants.SCENARIO_FIGHTING), ws_conn)
        session = decode(ws_conn.sent[0]).session
        wire = client_wire(session, 1, flags=RELIABLE, payload=SMALL_PAYLOAD)
        self.deliver(wire, ws_conn)
        self.deliver(wire, ws_conn)
        self.advance(constants.RETRANSMIT_MS)
        self.assertEqual(len(ws_conn.sent), 1)
        self.assertEqual(self.listener.packets.count(session), 2)

    def test_late_resend_beyond_32_seqs_gets_an_explicit_ack(self):
        late = client_wire(self.session, 1, flags=RELIABLE, payload=SMALL_PAYLOAD)
        self.deliver(late)
        self.deliver(client_wire(self.session, 100))
        count = len(self.conn.sent)
        self.deliver(late)
        self.advance(1)
        explicit = [p for p in self.sent_packets()[count:] if len(p.payload) == 1 + ACK_SEQ_BYTES]
        self.assertEqual([p.payload for p in explicit], [bytes([constants.EVENT_ACK, 1, 0, 0, 0])])

    def test_ack_event_with_a_seq_clears_that_packet_from_the_resend_queue(self):
        self.manager.send(self.session, reliable_event(), RECV_AT)
        payload = bytes([constants.EVENT_ACK]) + (2).to_bytes(ACK_SEQ_BYTES, "little")
        self.deliver(client_wire(self.session, 1, payload=payload))
        count = len(self.conn.sent)
        self.advance(constants.RETRANSMIT_MS)
        self.assertEqual(len(self.conn.sent), count)
        self.assertEqual(self.listener.packets, [])

    def test_ack_event_with_a_wrong_payload_length_counts_one_error(self):
        for payload in (bytes([constants.EVENT_ACK, 1]), bytes([constants.EVENT_ACK]) + bytes(ACK_SEQ_BYTES + 1)):
            self.deliver(client_wire(self.session, 1 + len(payload), payload=payload))
        self.assertEqual((self.line()["errors"], self.listener.packets), (2, []))

    def test_ack_event_without_a_seq_is_valid_and_never_reaches_the_game(self):
        self.deliver(client_wire(self.session, 1, payload=bytes([constants.EVENT_ACK])))
        self.assertEqual((self.line()["errors"], self.listener.packets), (0, []))

    def test_echo_session_on_udp_keeps_the_ack_fields_zero(self):
        manager = Manager(constants.SCENARIO_ECHO, make_collector())
        manager.set_listener(FakeListener())
        conn = FakeConn(1, is_lossy=True)
        manager.on_packet(conn, join_wire(constants.SCENARIO_ECHO), self.clock.now())
        welcome = decode(conn.sent[0])
        self.assertEqual((welcome.ack, welcome.ack_bits, welcome.flags), (0, 0, 0))


if __name__ == "__main__":
    unittest.main()
