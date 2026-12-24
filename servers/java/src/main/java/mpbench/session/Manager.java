package mpbench.session;

import java.util.ArrayList;
import java.util.EnumSet;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.concurrent.ConcurrentHashMap;
import java.util.function.LongSupplier;
import mpbench.applog.Limiter;
import mpbench.applog.Log;
import mpbench.metrics.Collector;
import mpbench.protocol.EventKind;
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
    private static final String REASON_ACK_PAYLOAD = "ack event payload is not valid";
    private static final int ACK_EVENT_SEQ_BYTES = 4;
    private static final int KIND_BYTES = 1;
    private static final byte[] ACK_EVENT_PAYLOAD = {(byte) EventKind.ACK.value()};
    /** The scenarios that use the UDP reliability layer. See SPEC "Reliability". */
    private static final Set<Scenario> RELIABLE_SCENARIOS = EnumSet.of(Scenario.FIGHTING);

    private record Joined(Session session, boolean isNew) {
    }

    private final Scenario scenario;
    private final Collector collector;
    private final int maxSessions;
    private final boolean useReliable;
    private final LongSupplier clock;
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
        this(scenario, collector, maxSessions, Clock::now);
    }

    /** The clock (nanoseconds) times the resends and the ack events. A test can replace it. */
    public Manager(Scenario scenario, Collector collector, int maxSessions, LongSupplier clock) {
        this.scenario = scenario;
        this.collector = collector;
        this.maxSessions = maxSessions;
        this.useReliable = RELIABLE_SCENARIOS.contains(scenario);
        this.clock = clock;
    }

    public void setListener(Listener listener) {
        this.listener = listener;
    }

    @Override
    public void onPacket(Conn from, byte[] data, long recvAt) {
        Packet packet;
        try {
            packet = PacketCodec.decode(data);
        } catch (PacketException error) {
            collector.addPacketIn(data.length);
            reject("invalid packet: " + error.getMessage(), from, "bytes", data.length);
            return;
        }
        if (isDuplicate(from, packet)) {
            return;
        }
        collector.addPacketIn(data.length);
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
            Reliability reliable = useReliable && from.isLossy() ? new Reliability(clock) : null;
            Session created = new Session(allocateId(), from, reliable);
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
        if (handleAckEvent(found, packet, from)) {
            return;
        }
        listener.onPacket(found.id(), packet, recvAt);
    }

    /**
     * Reads an ack event of a UDP session. The game never sees it. The payload is the kind byte alone,
     * or the kind byte and the seq that the sender can release.
     */
    private boolean handleAckEvent(Session found, Packet packet, Conn from) {
        byte[] payload = packet.payload();
        boolean isAck = packet.type() == MessageType.EVENT && payload.length > 0 && payload[0] == ACK_EVENT_PAYLOAD[0];
        if (found.reliable() == null || !isAck) {
            return false;
        }
        int extraBytes = payload.length - KIND_BYTES;
        if (extraBytes == ACK_EVENT_SEQ_BYTES) {
            found.reliable().release(readSeq(payload));
        } else if (extraBytes != 0) {
            reject(REASON_ACK_PAYLOAD, from, "session", found.id(), "bytes", payload.length);
        }
        return true;
    }

    private static long readSeq(byte[] ackPayload) {
        long seq = 0;
        for (int index = ACK_EVENT_SEQ_BYTES; index >= 1; index--) {
            seq = (seq << Byte.SIZE) | (ackPayload[index] & Protocol.MAX_U8);
        }
        return seq;
    }

    private static byte[] explicitAckPayload(long seq) {
        byte[] payload = new byte[KIND_BYTES + ACK_EVENT_SEQ_BYTES];
        payload[0] = ACK_EVENT_PAYLOAD[0];
        for (int index = 1; index <= ACK_EVENT_SEQ_BYTES; index++) {
            payload[index] = (byte) (seq >>> (Byte.SIZE * (index - 1)));
        }
        return payload;
    }

    /**
     * Reads the ack fields of a packet and tells if the session saw its seq before.
     * A duplicate counts as nothing: no packets_in, no error.
     */
    private boolean isDuplicate(Conn from, Packet packet) {
        if (!useReliable || packet.type() == MessageType.JOIN) {
            return false;
        }
        Session found = byId.get(packet.session());
        if (found == null || found.reliable() == null || !found.conn().key().equals(from.key())) {
            return false;
        }
        return !found.reliable().onReceive(packet);
    }

    /** Resends reliable packets and sends ack events. Call it about every 10 ms. */
    public void pollReliable() {
        if (!useReliable) {
            return;
        }
        for (Session target : byId.values()) {
            if (target.reliable() != null) {
                service(target);
            }
        }
    }

    private void service(Session target) {
        Reliability.PollResult result = target.reliable().poll();
        if (result.expired()) {
            Log.warn("session ended: reliable packet not acknowledged", "session", target.id(),
                    "remote", target.conn().remote());
            remove(target);
            return;
        }
        for (Packet resend : result.resends()) {
            write(target, resend);
        }
        for (long seq : result.explicitAcks()) {
            send(target, Packet.of(MessageType.EVENT, 0, explicitAckPayload(seq)), 0);
        }
        if (result.sendAck()) {
            send(target, Packet.of(MessageType.EVENT, 0, ACK_EVENT_PAYLOAD), 0);
        }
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
        write(target, target.stamp(packet.addressed(target.id(), 0, procUs)));
    }

    /** Encodes the packet, sends it and counts it. A resend uses it too. */
    private void write(Session target, Packet packet) {
        byte[] wire;
        try {
            wire = PacketCodec.encode(packet);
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
