package mpbench.session;

import java.util.concurrent.atomic.AtomicLong;
import mpbench.protocol.Packet;
import mpbench.protocol.Protocol;
import mpbench.transport.Conn;

final class Session {
    private final long id;
    private final Conn conn;
    private final AtomicLong outSeq = new AtomicLong();
    private final AtomicLong lastSeen = new AtomicLong();
    private final Reliability reliable;

    /** The reliability layer is null when the scenario or the transport needs none. */
    Session(long id, Conn conn, Reliability reliable) {
        this.id = id;
        this.conn = conn;
        this.reliable = reliable;
    }

    Reliability reliable() {
        return reliable;
    }

    /** Gives the packet its seq (and its ack fields on a reliable session). */
    Packet stamp(Packet packet) {
        if (reliable != null) {
            return reliable.stamp(packet);
        }
        return packet.withSeq(nextSeq());
    }

    long id() {
        return id;
    }

    Conn conn() {
        return conn;
    }

    /** The next sequence number of this sender. It starts at 1 and wraps as a u32. */
    long nextSeq() {
        return outSeq.incrementAndGet() & Protocol.MAX_U32;
    }

    long lastSeen() {
        return lastSeen.get();
    }

    void touch(long now) {
        lastSeen.set(now);
    }
}
