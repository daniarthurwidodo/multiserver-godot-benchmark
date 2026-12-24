package mpbench.protocol;

/**
 * One packet of SPEC section 1. A u32 field holds its value in a long, so that it is never negative.
 * The client time is a u64 held in a long: use {@link Long#toUnsignedString(long)} to print it.
 */
public record Packet(
        int version,
        MessageType type,
        int flags,
        long session,
        long seq,
        long ack,
        long ackBits,
        long clientTime,
        long serverProcUs,
        byte[] payload) {

    /** A packet with the current version, no flags and no session. The session manager sets the rest. */
    public static Packet of(MessageType type, long clientTime, byte[] payload) {
        return new Packet(Protocol.VERSION, type, 0, 0, 0, 0, 0, clientTime, 0, payload);
    }

    public Packet addressed(long newSession, long newSeq, long newServerProcUs) {
        return new Packet(version, type, flags, newSession, newSeq, ack, ackBits, clientTime, newServerProcUs, payload);
    }
}
