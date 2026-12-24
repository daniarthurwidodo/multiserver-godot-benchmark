package mpbench.games;

import java.nio.ByteBuffer;
import java.nio.ByteOrder;
import mpbench.protocol.EventKind;
import mpbench.protocol.MessageType;
import mpbench.protocol.Packet;
import mpbench.protocol.Protocol;

/** The payloads of the fighting messages. See SPEC "Fighting flow". */
final class FightingWire {
    static final int RESULT_SAME = 0;
    static final int RESULT_DIFFERENT = 1;
    static final int RESULT_BYTES = 1 + 2 * Integer.BYTES;
    static final int CHECKSUM_BYTES = 1 + 2 * Integer.BYTES;
    private static final int INPUT_HEADER_BYTES = Integer.BYTES + 1;
    private static final int BUTTONS_BYTES = Short.BYTES;
    private static final int INPUT_MIN_BYTES = INPUT_HEADER_BYTES + BUTTONS_BYTES;
    private static final int KIND_BYTES = 1;

    private FightingWire() {
    }

    static boolean isValidInput(byte[] payload) {
        if (payload.length < INPUT_MIN_BYTES) {
            return false;
        }
        int count = payload[Integer.BYTES] & Protocol.MAX_U8;
        if (count < 1 || count > Protocol.INPUT_REDUNDANCY_MAX) {
            return false;
        }
        return payload.length == INPUT_HEADER_BYTES + BUTTONS_BYTES * count;
    }

    static Packet reliableEvent(byte[] payload) {
        return Packet.reliableOf(MessageType.EVENT, 0, payload);
    }

    static byte[] matchStartPayload(int slot, long seed) {
        return buffer(KIND_BYTES + 1 + Integer.BYTES)
                .put((byte) EventKind.MATCH_START.value())
                .put((byte) slot)
                .putInt((int) seed)
                .array();
    }

    static byte[] desyncPayload(long frame) {
        return buffer(KIND_BYTES + Integer.BYTES)
                .put((byte) EventKind.DESYNC.value())
                .putInt((int) frame)
                .array();
    }

    static Packet resultReply(int status, byte[] firstResult) {
        byte[] payload = new byte[1 + firstResult.length];
        payload[0] = (byte) status;
        System.arraycopy(firstResult, 0, payload, 1, firstResult.length);
        return Packet.reliableOf(MessageType.RESULT, 0, payload);
    }

    static long checksumFrame(byte[] payload) {
        return readU32(payload, KIND_BYTES);
    }

    static long checksumHash(byte[] payload) {
        return readU32(payload, KIND_BYTES + Integer.BYTES);
    }

    private static long readU32(byte[] payload, int offset) {
        return ByteBuffer.wrap(payload).order(ByteOrder.LITTLE_ENDIAN).getInt(offset) & Protocol.MAX_U32;
    }

    private static ByteBuffer buffer(int size) {
        return ByteBuffer.allocate(size).order(ByteOrder.LITTLE_ENDIAN);
    }
}
