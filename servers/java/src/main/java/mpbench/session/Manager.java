package mpbench.session;

import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;
import mpbench.applog.Limiter;
import mpbench.applog.Log;
import mpbench.metrics.Collector;
import mpbench.protocol.MessageType;
import mpbench.protocol.Packet;
import mpbench.protocol.PacketCodec;
import mpbench.protocol.PacketException;
import mpbench.protocol.Protocol;
import mpbench.protocol.Scenario;
import mpbench.transport.Clock;
import mpbench.transport.Conn;
import mpbench.transport.Handler;

/** Owns the player sessions. It checks every packet before a game sees it. */
public final class Manager implements Handler {
    public static final long IDLE_TIMEOUT_NANOS = 30_000_000_000L;
    public static final int MAX_SESSIONS = 200_000;
    private static final long NANOS_PER_MICRO = 1000;
    private static final String REASON_LIMIT = "session limit reached";

    private record Joined(Session session, boolean isNew) {
    }

    private final Scenario scenario;
    private final Collector collector;
    private final int maxSessions;
    private final Limiter rejected = new Limiter();
    private final Limiter sendFailures = new Limiter();
    private final Object writeLock = new Object();
    private final Map<Long, Session> byId = new ConcurrentHashMap<>();
    private final Map<Object, Session> byRemote = new ConcurrentHashMap<>();
    private volatile Listener listener;
    private long nextId;

    public Manager(Scenario scenario, Collector collector) {
        this(scenario, collector, MAX_SESSIONS);
    }

    public Manager(Scenario scenario, Collector collector, int maxSessions) {
        this.scenario = scenario;
        this.collector = collector;
        this.maxSessions = maxSessions;
    }

    public void setListener(Listener listener) {
        this.listener = listener;
    }

    @Override
    public void onPacket(Conn from, byte[] data, long recvAt) {
        collector.addPacketIn(data.length);
        Packet packet;
        try {
            packet = PacketCodec.decode(data);
        } catch (PacketException error) {
            reject("invalid packet: " + error.getMessage(), from, "bytes", data.length);
            return;
        }
        if (packet.type() == MessageType.JOIN) {
            handleJoin(from, packet, recvAt);
            return;
        }
        handleSessionPacket(from, packet, recvAt);
    }

    @Override
    public void onInvalid(Conn from) {
        reject("non-binary WebSocket frame", from);
    }

    @Override
    public void onClose(Conn from) {
        Session found = byRemote.get(from.key());
        if (found != null) {
            remove(found);
        }
    }

    @Override
    public void onSendFailed(Conn to, Throwable cause) {
        collector.addError();
        sendFailures.warn("send failed", "remote", to.remote(), "error", cause.toString());
    }

    private void reject(String reason, Conn from, Object... fields) {
        collector.addError();
        Object[] all = new Object[fields.length + 4];
        all[0] = "reason";
        all[1] = reason;
        all[2] = "remote";
        all[3] = from.remote();
        System.arraycopy(fields, 0, all, 4, fields.length);
        rejected.warn("packet rejected", all);
    }

    private void handleJoin(Conn from, Packet packet, long recvAt) {
        int requested = packet.payload()[0] & Protocol.MAX_U8;
        if (requested != scenario.id()) {
            reject("join for another scenario", from, "got", requested, "want", scenario.id());
            return;
        }
        Joined joined = findOrCreate(from);
        if (joined == null) {
            reject(REASON_LIMIT, from);
            return;
        }
        if (joined.isNew()) {
            listener.onJoin(joined.session().id());
        }
        send(joined.session(), Packet.of(MessageType.WELCOME, packet.clientTime(), new byte[0]), recvAt);
    }

    /** Returns null when the session limit stops a new session. The new session has lastSeen before it is visible. */
    private Joined findOrCreate(Conn from) {
        synchronized (writeLock) {
            Session existing = byRemote.get(from.key());
            if (existing != null) {
                existing.touch(Clock.now());
                return new Joined(existing, false);
            }
            if (byId.size() >= maxSessions) {
                return null;
            }
            Session created = new Session(allocateId(), from);
            created.touch(Clock.now());
            byId.put(created.id(), created);
            byRemote.put(from.key(), created);
            collector.addClients(1);
            Log.debug("session created", "session", created.id(), "remote", from.remote());
            return new Joined(created, true);
        }
    }

    /**
     * Skips 0, which means "no session" on the wire, and IDs still in use after a wrap.
     * The caller holds the lock and has checked the session limit, so a free ID exists.
     */
    private long allocateId() {
        while (true) {
            nextId = (nextId + 1) & Protocol.MAX_U32;
            if (nextId != 0 && !byId.containsKey(nextId)) {
                return nextId;
            }
        }
    }

    private void handleSessionPacket(Conn from, Packet packet, long recvAt) {
        Session found = byId.get(packet.session());
        if (found == null) {
            reject("unknown session", from, "session", packet.session(), "type", packet.type().label());
            return;
        }
        if (!found.conn().key().equals(from.key())) {
            reject("session used from another remote", from, "session", packet.session());
            return;
        }
        found.touch(Clock.now());
        listener.onPacket(found.id(), packet, recvAt);
    }

    /** Sends a packet to a player. It does nothing when the session is gone. */
    public void send(long player, Packet packet, long recvAt) {
        Session found = byId.get(player);
        if (found != null) {
            send(found, packet, recvAt);
        }
    }

    /** Counts one error for a packet that a game dropped. */
    public void reject(long player, String reason) {
        collector.addError();
        rejected.warn("packet rejected", "reason", reason, "session", player);
    }

    private void send(Session target, Packet packet, long recvAt) {
        long procUs = 0;
        if (recvAt != 0) {
            procUs = Math.max((Clock.now() - recvAt) / NANOS_PER_MICRO, 0);
            collector.recordProc(procUs);
        }
        byte[] wire;
        try {
            wire = PacketCodec.encode(packet.addressed(target.id(), target.nextSeq(), procUs));
        } catch (PacketException error) {
            onSendFailed(target.conn(), error);
            return;
        }
        collector.addPacketOut(wire.length);
        target.conn().send(wire);
    }

    private void remove(Session target) {
        boolean isPresent;
        synchronized (writeLock) {
            isPresent = byId.remove(target.id()) != null;
            byRemote.remove(target.conn().key(), target);
        }
        if (!isPresent) {
            return;
        }
        collector.addClients(-1);
        collector.addDisconnect();
        Log.debug("session removed", "session", target.id(), "remote", target.conn().remote());
        listener.onLeave(target.id());
        target.conn().close();
    }

    /** Removes the sessions that sent no valid packet for {@link #IDLE_TIMEOUT_NANOS}. Call it about once each second. */
    public void removeIdle() {
        removeIdleAt(Clock.now());
    }

    void removeIdleAt(long now) {
        long cutoff = now - IDLE_TIMEOUT_NANOS;
        List<Session> idle = new ArrayList<>();
        for (Session candidate : byId.values()) {
            if (candidate.lastSeen() < cutoff) {
                idle.add(candidate);
            }
        }
        idle.forEach(this::remove);
    }

    /** Removes all sessions. The server calls it when it stops. */
    public void removeAll() {
        new ArrayList<>(byId.values()).forEach(this::remove);
    }
}
