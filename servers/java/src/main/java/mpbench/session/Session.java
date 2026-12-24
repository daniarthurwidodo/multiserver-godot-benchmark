package mpbench.session;

import java.util.concurrent.atomic.AtomicLong;
import mpbench.protocol.Protocol;
import mpbench.transport.Conn;

final class Session {
    private final long id;
    private final Conn conn;
    private final AtomicLong outSeq = new AtomicLong();
    private final AtomicLong lastSeen = new AtomicLong();

    Session(long id, Conn conn) {
        this.id = id;
        this.conn = conn;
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
