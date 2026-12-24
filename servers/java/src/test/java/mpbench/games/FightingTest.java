package mpbench.games;

import static org.junit.jupiter.api.Assertions.assertArrayEquals;
import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.nio.ByteBuffer;
import java.nio.ByteOrder;
import java.util.ArrayList;
import java.util.List;
import mpbench.match.PlayerOutput;
import mpbench.protocol.EventKind;
import mpbench.protocol.MessageType;
import mpbench.protocol.Packet;
import mpbench.protocol.Protocol;
import org.junit.jupiter.api.Test;

class FightingTest {
    private static final long MATCH_ID = 7;
    private static final long FIRST = 11;
    private static final long SECOND = 22;
    private static final long CLIENT_TIME = 4242;
    private static final long RECEIVE_TIME = 9000;
    private static final long FRAME = 59;
    private static final long HASH = 0xDEADBEEFL;
    private static final long OTHER_HASH = 0xCAFEBABEL;

    private record Sent(long player, Packet packet, long recvAt) {
    }

    private static final class FakeOutput implements PlayerOutput {
        final List<Sent> sent = new ArrayList<>();
        final List<String> reasons = new ArrayList<>();

        @Override
        public void send(long player, Packet packet, long recvAt) {
            sent.add(new Sent(player, packet, recvAt));
        }

        @Override
        public void reject(long player, String reason) {
            reasons.add(reason);
        }

        void clear() {
            sent.clear();
            reasons.clear();
        }
    }

    private final FakeOutput output = new FakeOutput();
    private int desyncCount;
    private final Fighting fighting = new Fighting(output, () -> desyncCount++, MATCH_ID);

    private void startMatch() {
        fighting.onJoin(FIRST);
        fighting.onJoin(SECOND);
        output.clear();
    }

    private static byte[] le(int... values) {
        ByteBuffer buffer = ByteBuffer.allocate(values.length * Integer.BYTES).order(ByteOrder.LITTLE_ENDIAN);
        for (int value : values) {
            buffer.putInt(value);
        }
        return buffer.array();
    }

    private static byte[] concat(byte[]... parts) {
        ByteBuffer buffer = ByteBuffer.allocate(java.util.Arrays.stream(parts).mapToInt(part -> part.length).sum());
        for (byte[] part : parts) {
            buffer.put(part);
        }
        return buffer.array();
    }

    private static byte[] input(int count) {
        byte[] payload = new byte[Integer.BYTES + 1 + 2 * count];
        payload[Integer.BYTES] = (byte) count;
        return payload;
    }

    private static Packet packet(MessageType type, byte[] payload) {
        return Packet.of(type, CLIENT_TIME, payload);
    }

    private static byte[] checksum(long frame, long hash) {
        return concat(new byte[] {(byte) EventKind.CHECKSUM.value()}, le((int) frame, (int) hash));
    }

    private static byte[] result(int winner, int frame, int hash) {
        return concat(new byte[] {(byte) winner}, le(frame, hash));
    }

    private void sendChecksums(long firstHash, long secondHash) {
        fighting.onPacket(FIRST, packet(MessageType.EVENT, checksum(FRAME, firstHash)), RECEIVE_TIME);
        fighting.onPacket(SECOND, packet(MessageType.EVENT, checksum(FRAME, secondHash)), RECEIVE_TIME);
    }

    @Test
    void theSecondPlayerStartsTheMatchForBothWithSlotAndSeed() {
        fighting.onJoin(FIRST);
        assertTrue(output.sent.isEmpty());
        fighting.onJoin(SECOND);

        assertEquals(2, output.sent.size());
        long seed = MATCH_ID ^ Protocol.XORSHIFT32_SEED;
        for (int slot = 0; slot < 2; slot++) {
            Sent start = output.sent.get(slot);
            assertEquals(slot == 0 ? FIRST : SECOND, start.player());
            assertEquals(MessageType.EVENT, start.packet().type());
            assertTrue(start.packet().isReliable());
            assertArrayEquals(concat(new byte[] {(byte) EventKind.MATCH_START.value(), (byte) slot}, le((int) seed)),
                    start.packet().payload());
        }
    }

    @Test
    void aThirdPlayerIsIgnored() {
        startMatch();
        fighting.onJoin(33);

        assertTrue(output.sent.isEmpty());
    }

    @Test
    void anInputGoesUnchangedToTheOtherPlayerOnly() {
        startMatch();
        byte[] payload = input(4);
        payload[0] = 5;
        fighting.onPacket(FIRST, packet(MessageType.INPUT, payload), RECEIVE_TIME);

        assertEquals(1, output.sent.size());
        Sent relayed = output.sent.get(0);
        assertEquals(SECOND, relayed.player());
        assertEquals(MessageType.INPUT, relayed.packet().type());
        assertFalse(relayed.packet().isReliable());
        assertEquals(CLIENT_TIME, relayed.packet().clientTime());
        assertEquals(RECEIVE_TIME, relayed.recvAt());
        assertArrayEquals(payload, relayed.packet().payload());
    }

    @Test
    void anInputOfTheSecondPlayerGoesToTheFirst() {
        startMatch();
        fighting.onPacket(SECOND, packet(MessageType.INPUT, input(1)), RECEIVE_TIME);

        assertEquals(FIRST, output.sent.get(0).player());
    }

    @Test
    void invalidInputsAreDroppedWithOneErrorEach() {
        startMatch();
        byte[][] invalid = {new byte[6], input(0), new byte[Integer.BYTES + 1 + 2 * 5], concat(input(2), new byte[1]), new byte[0]};
        invalid[2][Integer.BYTES] = 5;
        invalid[0][Integer.BYTES] = 1;
        for (byte[] payload : invalid) {
            fighting.onPacket(FIRST, packet(MessageType.INPUT, payload), RECEIVE_TIME);
        }

        assertTrue(output.sent.isEmpty());
        assertEquals(invalid.length, output.reasons.size());
    }

    @Test
    void equalChecksumsAreForgottenWithoutADesync() {
        startMatch();
        sendChecksums(HASH, HASH);
        sendChecksums(HASH, HASH);

        assertTrue(output.sent.isEmpty());
        assertEquals(0, desyncCount);
    }

    @Test
    void differentChecksumsCountOneDesyncAndTellBothPlayers() {
        startMatch();
        sendChecksums(HASH, OTHER_HASH);

        assertEquals(1, desyncCount);
        assertEquals(2, output.sent.size());
        assertEquals(FIRST, output.sent.get(0).player());
        assertEquals(SECOND, output.sent.get(1).player());
        for (Sent notice : output.sent) {
            assertTrue(notice.packet().isReliable());
            assertEquals(CLIENT_TIME, notice.packet().clientTime());
            assertArrayEquals(concat(new byte[] {(byte) EventKind.DESYNC.value()}, le((int) FRAME)), notice.packet().payload());
        }
    }

    @Test
    void theSamePlayerSendingTwiceDoesNotCompareWithItself() {
        startMatch();
        fighting.onPacket(FIRST, packet(MessageType.EVENT, checksum(FRAME, HASH)), RECEIVE_TIME);
        fighting.onPacket(FIRST, packet(MessageType.EVENT, checksum(FRAME, OTHER_HASH)), RECEIVE_TIME);

        assertEquals(0, desyncCount);
        fighting.onPacket(SECOND, packet(MessageType.EVENT, checksum(FRAME, HASH)), RECEIVE_TIME);
        assertEquals(0, desyncCount);
    }

    @Test
    void theWaitingListKeepsEightFramesAndDropsTheOldest() {
        startMatch();
        for (long frame = 0; frame <= Fighting.MAX_WAITING_FRAMES; frame++) {
            fighting.onPacket(FIRST, packet(MessageType.EVENT, checksum(frame, HASH)), RECEIVE_TIME);
        }
        fighting.onPacket(SECOND, packet(MessageType.EVENT, checksum(0, OTHER_HASH)), RECEIVE_TIME);
        assertEquals(0, desyncCount);

        fighting.onPacket(SECOND, packet(MessageType.EVENT, checksum(Fighting.MAX_WAITING_FRAMES, OTHER_HASH)), RECEIVE_TIME);
        assertEquals(1, desyncCount);
    }

    @Test
    void malformedChecksumsEmptyEventsAndUnknownKindsCountOneErrorEach() {
        startMatch();
        fighting.onPacket(FIRST, packet(MessageType.EVENT, new byte[] {(byte) EventKind.CHECKSUM.value(), 1}), RECEIVE_TIME);
        fighting.onPacket(FIRST, packet(MessageType.EVENT, new byte[0]), RECEIVE_TIME);
        fighting.onPacket(FIRST, packet(MessageType.EVENT, new byte[] {99}), RECEIVE_TIME);
        fighting.onPacket(FIRST, packet(MessageType.EVENT, new byte[] {(byte) EventKind.MATCH_START.value()}), RECEIVE_TIME);
        fighting.onPacket(FIRST, packet(MessageType.EVENT, new byte[] {(byte) EventKind.DESYNC.value()}), RECEIVE_TIME);

        assertEquals(5, output.reasons.size());
        assertTrue(output.sent.isEmpty());
    }

    @Test
    void anAckEventThatReachesTheGameIsIgnored() {
        startMatch();
        fighting.onPacket(FIRST, packet(MessageType.EVENT, new byte[] {(byte) EventKind.ACK.value()}), RECEIVE_TIME);

        assertTrue(output.reasons.isEmpty());
        assertTrue(output.sent.isEmpty());
    }

    @Test
    void equalResultsAnswerBothPlayersWithStatusSame() {
        startMatch();
        byte[] report = result(1, 600, 77);
        fighting.onPacket(FIRST, packet(MessageType.RESULT, report), RECEIVE_TIME);
        assertTrue(output.sent.isEmpty());
        fighting.onPacket(SECOND, packet(MessageType.RESULT, report), RECEIVE_TIME);

        assertEquals(0, desyncCount);
        assertEquals(2, output.sent.size());
        for (Sent reply : output.sent) {
            assertEquals(MessageType.RESULT, reply.packet().type());
            assertTrue(reply.packet().isReliable());
            assertArrayEquals(concat(new byte[] {0}, report), reply.packet().payload());
        }
    }

    @Test
    void differentResultsCountOneDesyncAndReplyWithTheFirstResult() {
        startMatch();
        byte[] first = result(0, 600, 77);
        fighting.onPacket(SECOND, packet(MessageType.RESULT, result(1, 600, 78)), RECEIVE_TIME);
        fighting.onPacket(FIRST, packet(MessageType.RESULT, first), RECEIVE_TIME);

        assertEquals(1, desyncCount);
        assertEquals(2, output.sent.size());
        assertEquals(1, output.sent.get(0).packet().payload()[0]);
    }

    @Test
    void theResultReplyIsSentOnce() {
        startMatch();
        byte[] report = result(1, 600, 77);
        fighting.onPacket(FIRST, packet(MessageType.RESULT, report), RECEIVE_TIME);
        fighting.onPacket(SECOND, packet(MessageType.RESULT, report), RECEIVE_TIME);
        fighting.onPacket(SECOND, packet(MessageType.RESULT, report), RECEIVE_TIME);

        assertEquals(2, output.sent.size());
    }

    @Test
    void aResultOfTheWrongSizeCountsOneError() {
        startMatch();
        fighting.onPacket(FIRST, packet(MessageType.RESULT, new byte[8]), RECEIVE_TIME);

        assertEquals(1, output.reasons.size());
    }

    @Test
    void aPlayerThatLeftReceivesNothing() {
        startMatch();
        fighting.onLeave(SECOND);
        fighting.onPacket(FIRST, packet(MessageType.INPUT, input(1)), RECEIVE_TIME);
        sendChecksums(HASH, OTHER_HASH);

        assertEquals(1, desyncCount);
        assertEquals(1, output.sent.size());
        assertEquals(FIRST, output.sent.get(0).player());
    }

    @Test
    void packetsOfAnUnknownPlayerAndOtherTypesAreIgnored() {
        startMatch();
        fighting.onPacket(99, packet(MessageType.INPUT, input(1)), RECEIVE_TIME);
        fighting.onPacket(FIRST, packet(MessageType.PING, new byte[0]), RECEIVE_TIME);

        assertTrue(output.sent.isEmpty());
        assertTrue(output.reasons.isEmpty());
    }

    @Test
    void theSeedUsesTheMatchIdOfEachMatch() {
        FakeOutput other = new FakeOutput();
        Fighting second = new Fighting(other, () -> { }, 2);
        second.onJoin(FIRST);
        second.onJoin(SECOND);
        byte[] payload = other.sent.get(0).packet().payload();
        long seed = ByteBuffer.wrap(payload, 2, Integer.BYTES).order(ByteOrder.LITTLE_ENDIAN).getInt() & Protocol.MAX_U32;

        assertEquals(2 ^ Protocol.XORSHIFT32_SEED, seed);
    }
}
