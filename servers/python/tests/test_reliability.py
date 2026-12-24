import unittest

from mpbench.protocol import Packet, constants
from mpbench.session.reliability import Reliability
from tests.fakes import FakeClock

RELIABLE = constants.FLAG_RELIABLE
RETRANSMIT_MS = constants.RETRANSMIT_MS
ACK_DELAY_MS = constants.ACK_DELAY_MS
WINDOW = 64
ACK_BITS = 32


def outgoing(flags=0):
    return Packet(message_type=constants.TYPE_EVENT, flags=flags, payload=b"x")


def incoming(seq, flags=0, ack=0, ack_bits=0):
    return Packet(message_type=constants.TYPE_EVENT, flags=flags, seq=seq, ack=ack, ack_bits=ack_bits)


class ReliabilityTest(unittest.TestCase):
    def setUp(self):
        self.clock = FakeClock()
        self.state = Reliability(self.clock.now)

    def stamp(self, flags=0):
        packet = outgoing(flags)
        self.state.stamp(packet)
        return packet

    def test_stamp_numbers_packets_from_one(self):
        self.assertEqual([self.stamp().seq for _ in range(3)], [1, 2, 3])

    def test_stamp_fills_ack_and_ack_bits_from_received_packets(self):
        for seq in (1, 2, 4, 5):
            self.state.on_receive(incoming(seq))
        packet = self.stamp()
        self.assertEqual((packet.ack, packet.ack_bits), (5, 0b1101))

    def test_ack_is_zero_before_any_packet_arrives(self):
        packet = self.stamp()
        self.assertEqual((packet.ack, packet.ack_bits), (0, 0))

    def test_duplicate_is_dropped(self):
        self.assertTrue(self.state.on_receive(incoming(7)))
        self.assertFalse(self.state.on_receive(incoming(7)))

    def test_out_of_order_packet_inside_the_window_is_new_once(self):
        self.state.on_receive(incoming(10))
        self.assertTrue(self.state.on_receive(incoming(8)))
        self.assertFalse(self.state.on_receive(incoming(8)))

    def test_window_edges(self):
        self.state.on_receive(incoming(100))
        self.assertTrue(self.state.on_receive(incoming(100 - (WINDOW - 1))))
        self.assertFalse(self.state.on_receive(incoming(100 - WINDOW)))
        self.assertFalse(self.state.on_receive(incoming(1)))

    def test_big_jump_forgets_the_old_window(self):
        self.state.on_receive(incoming(5))
        self.state.on_receive(incoming(5 + WINDOW))
        self.assertFalse(self.state.on_receive(incoming(5)))
        self.assertTrue(self.state.on_receive(incoming(5 + WINDOW - 1)))

    def test_reliable_packet_is_resent_every_interval_with_the_same_seq(self):
        sent = self.stamp(RELIABLE)
        self.clock.advance_ms(RETRANSMIT_MS - 1)
        self.assertEqual(self.state.poll().resends, [])
        self.clock.advance_ms(1)
        resends = self.state.poll().resends
        self.assertEqual([packet.seq for packet in resends], [sent.seq])
        self.clock.advance_ms(RETRANSMIT_MS - 1)
        self.assertEqual(self.state.poll().resends, [])
        self.clock.advance_ms(1)
        self.assertEqual(len(self.state.poll().resends), 1)

    def test_unreliable_packet_is_never_resent(self):
        self.stamp()
        self.clock.advance_ms(10 * RETRANSMIT_MS)
        self.assertEqual(self.state.poll().resends, [])

    def test_ack_field_stops_the_resend(self):
        sent = self.stamp(RELIABLE)
        self.state.on_receive(incoming(1, ack=sent.seq))
        self.clock.advance_ms(RETRANSMIT_MS)
        self.assertEqual(self.state.poll().resends, [])

    def test_ack_bits_stop_the_resend_of_an_earlier_packet(self):
        first, second = self.stamp(RELIABLE), self.stamp(RELIABLE)
        self.state.on_receive(incoming(1, ack=second.seq, ack_bits=0b1))
        self.clock.advance_ms(RETRANSMIT_MS)
        self.assertEqual((first.seq, self.state.poll().resends), (1, []))

    def test_ack_bits_name_only_32_packets_before_the_ack(self):
        packets = [self.stamp(RELIABLE) for _ in range(40)]
        self.state.on_receive(incoming(1, ack=packets[-1].seq, ack_bits=(1 << ACK_BITS) - 1))
        self.clock.advance_ms(RETRANSMIT_MS)
        resent = {packet.seq for packet in self.state.poll().resends}
        self.assertEqual(resent, set(range(1, 40 - ACK_BITS)))

    def test_resent_packet_carries_the_current_ack_fields(self):
        self.stamp(RELIABLE)
        self.state.on_receive(incoming(3))
        self.clock.advance_ms(RETRANSMIT_MS)
        resent = self.state.poll().resends[0]
        self.assertEqual(resent.ack, 3)

    def test_session_expires_after_all_resends_without_ack(self):
        self.stamp(RELIABLE)
        resend_count = 0
        for _ in range(constants.RETRANSMIT_ATTEMPTS):
            self.clock.advance_ms(RETRANSMIT_MS)
            result = self.state.poll()
            self.assertFalse(result.expired)
            resend_count += len(result.resends)
        self.assertEqual(resend_count, constants.RETRANSMIT_ATTEMPTS)
        self.clock.advance_ms(RETRANSMIT_MS)
        self.assertTrue(self.state.poll().expired)

    def test_ack_event_is_due_after_the_delay_when_nothing_was_sent(self):
        self.state.on_receive(incoming(1, RELIABLE))
        self.clock.advance_ms(ACK_DELAY_MS - 1)
        self.assertFalse(self.state.poll().send_ack)
        self.clock.advance_ms(1)
        self.assertTrue(self.state.poll().send_ack)

    def test_ack_event_is_not_due_for_an_unreliable_packet_or_after_any_packet_was_sent(self):
        self.state.on_receive(incoming(1))
        self.clock.advance_ms(ACK_DELAY_MS)
        self.assertFalse(self.state.poll().send_ack)
        self.state.on_receive(incoming(2, RELIABLE))
        self.stamp()
        self.clock.advance_ms(ACK_DELAY_MS - 1)
        self.assertFalse(self.state.poll().send_ack)

    def test_duplicate_reliable_packet_starts_the_ack_again(self):
        self.state.on_receive(incoming(1, RELIABLE))
        self.stamp()
        self.state.on_receive(incoming(1, RELIABLE))
        self.clock.advance_ms(ACK_DELAY_MS)
        self.assertTrue(self.state.poll().send_ack)

    def test_reliable_packet_more_than_32_below_the_highest_gets_an_explicit_ack(self):
        self.state.on_receive(incoming(1, RELIABLE))
        self.state.on_receive(incoming(100))
        self.assertFalse(self.state.on_receive(incoming(1, RELIABLE)))
        self.assertEqual(self.state.poll().explicit_acks, [1])
        self.assertEqual(self.state.poll().explicit_acks, [])

    def test_packets_that_ack_bits_can_name_get_no_explicit_ack(self):
        self.state.on_receive(incoming(1, RELIABLE))
        self.state.on_receive(incoming(1 + ACK_BITS))
        self.state.on_receive(incoming(1, RELIABLE))
        self.assertEqual(self.state.poll().explicit_acks, [])

    def test_a_new_old_reliable_packet_also_gets_an_explicit_ack(self):
        self.state.on_receive(incoming(100))
        self.assertTrue(self.state.on_receive(incoming(50, RELIABLE)))
        self.assertEqual(self.state.poll().explicit_acks, [50])

    def test_release_removes_one_packet_from_the_resend_queue(self):
        first, second = self.stamp(RELIABLE), self.stamp(RELIABLE)
        self.state.release(first.seq)
        self.clock.advance_ms(RETRANSMIT_MS)
        self.assertEqual([packet.seq for packet in self.state.poll().resends], [second.seq])

    def test_sequence_numbers_wrap_without_failing(self):
        self.state.on_receive(incoming(constants.UINT32_MASK))
        self.assertTrue(self.state.on_receive(incoming(1)))
        self.assertFalse(self.state.on_receive(incoming(constants.UINT32_MASK)))


if __name__ == "__main__":
    unittest.main()
