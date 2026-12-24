package mpbench.protocol;

import java.lang.invoke.MethodHandles;
import java.lang.invoke.VarHandle;
import java.nio.ByteOrder;
import java.util.Arrays;

/** Reads and writes the wire form of SPEC section 1. All integers are little-endian. */
public final class PacketCodec {
    private static final VarHandle INT_LE =
            MethodHandles.byteArrayViewVarHandle(int[].class, ByteOrder.LITTLE_ENDIAN);
    private static final VarHandle LONG_LE =
            MethodHandles.byteArrayViewVarHandle(long[].class, ByteOrder.LITTLE_ENDIAN);

    private static final int OFFSET_VERSION = 0;
    private static final int OFFSET_TYPE = 1;
    private static final int OFFSET_FLAGS = 2;
    private static final int OFFSET_SESSION = 3;
    private static final int OFFSET_SEQ = 7;
    private static final int OFFSET_ACK = 11;
    private static final int OFFSET_ACK_BITS = 15;
    private static final int OFFSET_CLIENT_TIME = 19;
    private static final int OFFSET_PROC_US = 27;

    private PacketCodec() {
    }

    /** Checks and parses one packet. The payload is a copy: the caller may reuse the array. */
    public static Packet decode(byte[] data) throws PacketException {
        if (data.length < Protocol.HEADER_BYTES) {
            throw PacketException.Reason.TOO_SHORT.exception();
        }
        if (data.length > Protocol.MAX_PACKET_BYTES) {
            throw PacketException.Reason.TOO_LARGE.exception();
        }
        int version = data[OFFSET_VERSION] & Protocol.MAX_U8;
        MessageType type = MessageType.fromValue(data[OFFSET_TYPE] & Protocol.MAX_U8);
        int flags = data[OFFSET_FLAGS] & Protocol.MAX_U8;
        validate(version, type, flags, data.length - Protocol.HEADER_BYTES);
        byte[] payload = Arrays.copyOfRange(data, Protocol.HEADER_BYTES, data.length);
        return new Packet(version, type, flags,
                readU32(data, OFFSET_SESSION), readU32(data, OFFSET_SEQ),
                readU32(data, OFFSET_ACK), readU32(data, OFFSET_ACK_BITS),
                (long) LONG_LE.get(data, OFFSET_CLIENT_TIME), readU32(data, OFFSET_PROC_US), payload);
    }

    /** Validates the packet and returns its wire form. A u32 field keeps its low 32 bits. */
    public static byte[] encode(Packet packet) throws PacketException {
        validate(packet.version(), packet.type(), packet.flags(), packet.payload().length);
        byte[] wire = new byte[Protocol.HEADER_BYTES + packet.payload().length];
        wire[OFFSET_VERSION] = (byte) packet.version();
        wire[OFFSET_TYPE] = (byte) packet.type().value();
        wire[OFFSET_FLAGS] = (byte) packet.flags();
        INT_LE.set(wire, OFFSET_SESSION, (int) packet.session());
        INT_LE.set(wire, OFFSET_SEQ, (int) packet.seq());
        INT_LE.set(wire, OFFSET_ACK, (int) packet.ack());
        INT_LE.set(wire, OFFSET_ACK_BITS, (int) packet.ackBits());
        LONG_LE.set(wire, OFFSET_CLIENT_TIME, packet.clientTime());
        INT_LE.set(wire, OFFSET_PROC_US, (int) packet.serverProcUs());
        System.arraycopy(packet.payload(), 0, wire, Protocol.HEADER_BYTES, packet.payload().length);
        return wire;
    }

    private static long readU32(byte[] data, int offset) {
        return ((int) INT_LE.get(data, offset)) & Protocol.MAX_U32;
    }

    private static void validate(int version, MessageType type, int flags, int payloadLength)
            throws PacketException {
        if (version != Protocol.VERSION) {
            throw PacketException.Reason.VERSION.exception();
        }
        if (type == null) {
            throw PacketException.Reason.TYPE.exception();
        }
        if ((flags & ~Protocol.ALLOWED_FLAGS) != 0) {
            throw PacketException.Reason.FLAGS.exception();
        }
        validatePayload(type, payloadLength);
    }

    private static void validatePayload(MessageType type, int payloadLength) throws PacketException {
        if (payloadLength > Protocol.MAX_PAYLOAD_BYTES) {
            throw PacketException.Reason.TOO_LARGE.exception();
        }
        boolean isBadJoin = type == MessageType.JOIN && payloadLength != Protocol.JOIN_PAYLOAD_BYTES;
        boolean isBadWelcome = type == MessageType.WELCOME && payloadLength != Protocol.WELCOME_PAYLOAD_BYTES;
        if (isBadJoin || isBadWelcome) {
            throw PacketException.Reason.PAYLOAD.exception();
        }
    }
}
