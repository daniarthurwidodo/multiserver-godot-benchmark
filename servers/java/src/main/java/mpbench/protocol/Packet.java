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

    /** A reliable packet: the sender keeps it and resends it until the receiver acknowledges it. */
    public static Packet reliableOf(MessageType type, long clientTime, byte[] payload) {
        return new Packet(Protocol.VERSION, type, Protocol.FLAG_RELIABLE, 0, 0, 0, 0, clientTime, 0, payload);
    }

    public boolean isReliable() {
        return (flags & Protocol.FLAG_RELIABLE) != 0;
    }

    public Packet withClientTime(long newClientTime) {
        return new Packet(version, type, flags, session, seq, ack, ackBits, newClientTime, serverProcUs, payload);
    }

    public Packet withSeq(long newSeq) {
        return new Packet(version, type, flags, session, newSeq, ack, ackBits, clientTime, serverProcUs, payload);
    }

    public Packet withAck(long newAck, long newAckBits) {
        return new Packet(version, type, flags, session, seq, newAck, newAckBits, clientTime, serverProcUs, payload);
    }

    public Packet addressed(long newSession, long newSeq, long newServerProcUs) {
        return new Packet(version, type, flags, newSession, newSeq, ack, ackBits, clientTime, newServerProcUs, payload);
    }
}
