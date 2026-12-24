package mpbench.session;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.util.List;
import mpbench.protocol.MessageType;
import mpbench.protocol.Packet;
import mpbench.protocol.Protocol;
import org.junit.jupiter.api.Test;

class ReliabilityTest {
    private static final long START_NANOS = 5_000_000_000L;
    private static final long MILLI = 1_000_000L;
    private static final byte[] PAYLOAD = {1, 2, 3};

    private final long[] now = {START_NANOS};
    private final Reliability reliability = new Reliability(() -> now[0]);

    private void advanceMillis(long millis) {
        now[0] += millis * MILLI;
    }

    private static Packet reliableFromPeer(long seq) {
        return Packet.reliableOf(MessageType.INPUT, 0, PAYLOAD).withSeq(seq);
    }

    private static Packet plainFromPeer(long seq) {
        return Packet.of(MessageType.INPUT, 0, PAYLOAD).withSeq(seq);
    }

    private Packet stampReliable() {
        return reliability.stamp(Packet.reliableOf(MessageType.INPUT, 0, PAYLOAD));
    }

    @Test
    void stampGivesSeqFromOneAndCountsEveryPacket() {
        assertEquals(1, reliability.stamp(Packet.of(MessageType.PING, 0, PAYLOAD)).seq());
        assertEquals(2, stampReliable().seq());
        assertEquals(3, reliability.stamp(Packet.of(MessageType.PING, 0, PAYLOAD)).seq());
    }

    @Test
    void ackFieldsAreZeroBeforeAnyPacketArrives() {
        Packet stamped = stampReliable();

        assertEquals(0, stamped.ack());
        assertEquals(0, stamped.ackBits());
    }

    @Test
    void ackBitsNameThePacketsBeforeAck() {
        reliability.onReceive(plainFromPeer(1));
        reliability.onReceive(plainFromPeer(2));
        reliability.onReceive(plainFromPeer(4));
        Packet stamped = stampReliable();

        assertEquals(4, stamped.ack());
        assertEquals(0b110, stamped.ackBits());
    }

    @Test
    void ackBitsShiftWhenALaterPacketArrives() {
        reliability.onReceive(plainFromPeer(1));
        reliability.onReceive(plainFromPeer(3));
        Packet stamped = stampReliable();

        assertEquals(3, stamped.ack());
        assertEquals(0b10, stamped.ackBits());
    }

    @Test
    void aSeqThatWasSeenBeforeIsADuplicate() {
        assertTrue(reliability.onReceive(plainFromPeer(5)));
        assertTrue(reliability.onReceive(plainFromPeer(3)));
        assertFalse(reliability.onReceive(plainFromPeer(5)));
        assertFalse(reliability.onReceive(plainFromPeer(3)));
    }

    @Test
    void receiveWindowKeepsTheLast64Seqs() {
        reliability.onReceive(plainFromPeer(100));
        long oldestInWindow = 100 - (Reliability.RECEIVE_WINDOW_SIZE - 1);

        assertTrue(reliability.onReceive(plainFromPeer(oldestInWindow)));
        assertFalse(reliability.onReceive(plainFromPeer(oldestInWindow)));
        assertFalse(reliability.onReceive(plainFromPeer(oldestInWindow - 1)));
    }

    @Test
    void aJumpOfMoreThanTheWindowForgetsTheOldSeqs() {
        reliability.onReceive(plainFromPeer(10));
        reliability.onReceive(plainFromPeer(10 + Reliability.RECEIVE_WINDOW_SIZE));

        assertFalse(reliability.onReceive(plainFromPeer(10)));
        assertTrue(reliability.onReceive(plainFromPeer(12)));
    }

    @Test
    void anAckReleasesThePacketsThatAckAndAckBitsCover() {
        stampReliable();
        stampReliable();
        stampReliable();
        reliability.onReceive(plainFromPeer(1).withAck(3, 0b01));
        advanceMillis(Protocol.RETRANSMIT_MS);
        List<Packet> resends = reliability.poll().resends();

        assertEquals(1, resends.size());
        assertEquals(1, resends.get(0).seq());
    }

    @Test
    void aUnreliablePacketIsNeverResent() {
        reliability.stamp(Packet.of(MessageType.PING, 0, PAYLOAD));
        advanceMillis(10 * Protocol.RETRANSMIT_MS);

        assertTrue(reliability.poll().resends().isEmpty());
    }

    @Test
    void aReliablePacketIsResentEveryRetransmitInterval() {
        Packet first = stampReliable();
        advanceMillis(Protocol.RETRANSMIT_MS - 1);
        assertTrue(reliability.poll().resends().isEmpty());

        advanceMillis(1);
        List<Packet> resends = reliability.poll().resends();
        assertEquals(1, resends.size());
        assertEquals(first.seq(), resends.get(0).seq());

        advanceMillis(Protocol.RETRANSMIT_MS / 2);
        assertTrue(reliability.poll().resends().isEmpty());
        advanceMillis(Protocol.RETRANSMIT_MS / 2);
        assertEquals(1, reliability.poll().resends().size());
    }

    @Test
    void aResendCarriesTheCurrentAckFields() {
        stampReliable();
        reliability.onReceive(plainFromPeer(7));
        advanceMillis(Protocol.RETRANSMIT_MS);
        Packet resend = reliability.poll().resends().get(0);

        assertEquals(7, resend.ack());
    }

    @Test
    void theSessionEndsAfterTheResendLimit() {
        stampReliable();
        for (int attempt = 1; attempt <= Protocol.RETRANSMIT_ATTEMPTS; attempt++) {
            advanceMillis(Protocol.RETRANSMIT_MS);
            Reliability.PollResult result = reliability.poll();
            assertEquals(1, result.resends().size(), "attempt " + attempt);
            assertFalse(result.expired());
        }
        advanceMillis(Protocol.RETRANSMIT_MS);

        assertTrue(reliability.poll().expired());
    }

    @Test
    void anAckBeforeTheLimitKeepsTheSessionAlive() {
        Packet sent = stampReliable();
        for (int attempt = 1; attempt < Protocol.RETRANSMIT_ATTEMPTS; attempt++) {
            advanceMillis(Protocol.RETRANSMIT_MS);
            reliability.poll();
        }
        reliability.onReceive(plainFromPeer(1).withAck(sent.seq(), 0));
        advanceMillis(5 * Protocol.RETRANSMIT_MS);

        Reliability.PollResult result = reliability.poll();
        assertFalse(result.expired());
        assertTrue(result.resends().isEmpty());
    }

    @Test
    void anAckEventIsDueAfterTheAckDelayForAReliablePacket() {
        reliability.onReceive(reliableFromPeer(1));
        advanceMillis(Protocol.ACK_DELAY_MS - 1);
        assertFalse(reliability.poll().sendAck());

        advanceMillis(1);
        assertTrue(reliability.poll().sendAck());
    }

    @Test
    void noAckEventIsDueForAnUnreliablePacket() {
        reliability.onReceive(plainFromPeer(1));
        advanceMillis(10 * Protocol.ACK_DELAY_MS);

        assertFalse(reliability.poll().sendAck());
    }

    @Test
    void sendingAPacketCarriesTheAckSoNoAckEventIsDue() {
        reliability.onReceive(reliableFromPeer(1));
        advanceMillis(Protocol.ACK_DELAY_MS);
        reliability.stamp(Packet.of(MessageType.INPUT, 0, PAYLOAD));
        advanceMillis(Protocol.ACK_DELAY_MS - 1);

        assertFalse(reliability.poll().sendAck());
    }

    @Test
    void aPacketMoreThan32BelowTheHighestNeedsAnExplicitAck() {
        reliability.onReceive(reliableFromPeer(100));
        assertTrue(reliability.onReceive(reliableFromPeer(60)));
        assertFalse(reliability.onReceive(reliableFromPeer(60)));
        assertTrue(reliability.onReceive(reliableFromPeer(68)));

        assertEquals(List.of(60L, 60L), reliability.poll().explicitAcks());
        assertTrue(reliability.poll().explicitAcks().isEmpty());
    }

    @Test
    void aPacketWithin32OfTheHighestNeedsNoExplicitAck() {
        reliability.onReceive(reliableFromPeer(100));
        reliability.onReceive(reliableFromPeer(68));

        assertTrue(reliability.poll().explicitAcks().isEmpty());
    }

    @Test
    void releaseRemovesOnePacketFromTheResendQueue() {
        Packet first = stampReliable();
        stampReliable();
        reliability.release(first.seq());
        advanceMillis(Protocol.RETRANSMIT_MS);

        List<Packet> resends = reliability.poll().resends();
        assertEquals(1, resends.size());
        assertEquals(2, resends.get(0).seq());
    }
}
