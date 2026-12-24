package mpbench.session;

import java.util.ArrayList;
import java.util.List;
import java.util.function.LongSupplier;
import mpbench.protocol.Packet;
import mpbench.protocol.Protocol;

/**
 * The reliability state of one UDP session: sequence numbers, acks and resends. See SPEC "Reliability".
 * The clock returns nanoseconds. A test can replace it. Every method is safe for concurrent use.
 */
final class Reliability {
    static final long RETRANSMIT_NANOS = Protocol.RETRANSMIT_MS * 1_000_000L;
    static final long ACK_DELAY_NANOS = Protocol.ACK_DELAY_MS * 1_000_000L;
    static final int RECEIVE_WINDOW_SIZE = 64;
    static final int ACK_BITS_COUNT = 32;
    private static final PollResult NOTHING_TO_DO = new PollResult(List.of(), List.of(), false, false);

    /** What the owner of the session must do after a poll. */
    record PollResult(List<Packet> resends, List<Long> explicitAcks, boolean sendAck, boolean expired) {
    }

    private static final class Pending {
        private Packet packet;
        private long lastSentAt;
        private int resends;

        Pending(Packet packet, long lastSentAt) {
            this.packet = packet;
            this.lastSentAt = lastSentAt;
        }
    }

    private final LongSupplier clock;
    private final List<Pending> pending = new ArrayList<>();
    /** Seqs that ack_bits can no longer name (more than 32 below highest). */
    private List<Long> explicitAcks = new ArrayList<>();
    private long nextSeq;
    /** Highest seq received, 0 before the first packet. */
    private long highest;
    /** Bit i is set when the packet highest - i arrived. */
    private long window;
    private boolean isAckPending;
    private long lastSentAt;

    Reliability(LongSupplier clock) {
        this.clock = clock;
        this.lastSentAt = clock.getAsLong();
    }

    /** Gives the packet its seq and ack fields. It keeps a reliable packet for resend. */
    synchronized Packet stamp(Packet packet) {
        long now = clock.getAsLong();
        nextSeq = (nextSeq + 1) & Protocol.MAX_U32;
        Packet stamped = packet.withSeq(nextSeq).withAck(highest, ackBits());
        markSent(now);
        if (stamped.isReliable()) {
            pending.add(new Pending(stamped, now));
        }
        return stamped;
    }

    /** Reads the ack fields and records the seq. Returns false for a duplicate. */
    synchronized boolean onReceive(Packet packet) {
        acknowledge(packet.ack(), packet.ackBits());
        if (packet.isReliable()) {
            isAckPending = true;
        }
        boolean isNew = record(packet.seq());
        boolean isFarBehind = (int) (highest - packet.seq()) > ACK_BITS_COUNT;
        if (packet.isReliable() && isFarBehind) {
            explicitAcks.add(packet.seq());
        }
        return isNew;
    }

    /** Removes one packet from the resend queue. An explicit ack event calls it. */
    synchronized void release(long seq) {
        pending.removeIf(entry -> entry.packet.seq() == seq);
    }

    /** Returns the packets to resend and tells if an ack event is due or the session is dead. */
    synchronized PollResult poll() {
        long now = clock.getAsLong();
        List<Long> acks = explicitAcks;
        if (!acks.isEmpty()) {
            explicitAcks = new ArrayList<>();
        }
        List<Packet> resends = new ArrayList<>(0);
        for (Pending entry : pending) {
            if (now - entry.lastSentAt < RETRANSMIT_NANOS) {
                continue;
            }
            if (entry.resends >= Protocol.RETRANSMIT_ATTEMPTS) {
                return new PollResult(List.of(), List.of(), false, true);
            }
            entry.resends++;
            entry.lastSentAt = now;
            entry.packet = entry.packet.withAck(highest, ackBits());
            resends.add(entry.packet);
        }
        if (!resends.isEmpty()) {
            markSent(now);
        }
        boolean sendAck = isAckPending && now - lastSentAt >= ACK_DELAY_NANOS;
        if (resends.isEmpty() && acks.isEmpty() && !sendAck) {
            return NOTHING_TO_DO;
        }
        return new PollResult(resends, acks, sendAck, false);
    }

    private void markSent(long now) {
        lastSentAt = now;
        isAckPending = false;
    }

    private long ackBits() {
        return (window >>> 1) & Protocol.MAX_U32;
    }

    private void acknowledge(long ack, long ackBits) {
        pending.removeIf(entry -> covers(ack, ackBits, entry.packet.seq()));
    }

    /** True when seq is the ack itself or one of the 32 packets before it that ackBits marks. */
    static boolean covers(long ack, long ackBits, long seq) {
        long behind = (ack - seq) & Protocol.MAX_U32;
        if (behind == 0) {
            return true;
        }
        return behind <= ACK_BITS_COUNT && ((ackBits >>> (behind - 1)) & 1) == 1;
    }

    /** Returns false when seq was seen before or is older than the receive window. */
    private boolean record(long seq) {
        if (seq == 0) {
            return true;
        }
        if (highest == 0) {
            highest = seq;
            window = 1;
            return true;
        }
        int ahead = (int) (seq - highest);
        if (ahead > 0) {
            advance(seq, ahead);
            return true;
        }
        long age = (highest - seq) & Protocol.MAX_U32;
        if (age >= RECEIVE_WINDOW_SIZE || (window & (1L << age)) != 0) {
            return false;
        }
        window |= 1L << age;
        return true;
    }

    private void advance(long seq, int shift) {
        highest = seq;
        window = shift >= RECEIVE_WINDOW_SIZE ? 1 : (window << shift) | 1;
    }
}
