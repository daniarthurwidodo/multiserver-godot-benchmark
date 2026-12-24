package mpbench.session;

import static org.junit.jupiter.api.Assertions.assertArrayEquals;
import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertNotEquals;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.util.ArrayList;
import java.util.List;
import mpbench.metrics.Collector;
import mpbench.protocol.MessageType;
import mpbench.protocol.Packet;
import mpbench.protocol.PacketCodec;
import mpbench.protocol.PacketException;
import mpbench.protocol.Protocol;
import mpbench.protocol.Scenario;
import mpbench.transport.Clock;
import mpbench.transport.Conn;
import org.junit.jupiter.api.Test;

class ManagerTest {
    private static final long CLIENT_TIME = 1_000_000;

    private static final class FakeConn implements Conn {
        private final String name;
        final List<byte[]> written = new ArrayList<>();
        boolean isClosed;

        FakeConn(String name) {
            this.name = name;
        }

        @Override
        public String remote() {
            return name;
        }

        @Override
        public Object key() {
            return name;
        }

        @Override
        public void send(byte[] data) {
            written.add(data);
        }

        @Override
        public void close() {
            isClosed = true;
        }

        Packet lastPacket() throws PacketException {
            return PacketCodec.decode(written.get(written.size() - 1));
        }
    }

    private static final class FakeListener implements Listener {
        final List<Long> joined = new ArrayList<>();
        final List<Long> left = new ArrayList<>();
        final List<Packet> packets = new ArrayList<>();

        @Override
        public void onJoin(long player) {
            joined.add(player);
        }

        @Override
        public void onPacket(long player, Packet packet, long recvAt) {
            packets.add(packet);
        }

        @Override
        public void onLeave(long player) {
            left.add(player);
        }
    }

    private final Collector collector = new Collector(new Collector.Labels("java", "echo"));
    private final FakeListener listener = new FakeListener();

    private Manager newManager(Scenario scenario, int maxSessions) {
        Manager manager = new Manager(scenario, collector, maxSessions);
        manager.setListener(listener);
        return manager;
    }

    private static byte[] joinWire(int scenarioId) throws PacketException {
        return PacketCodec.encode(Packet.of(MessageType.JOIN, CLIENT_TIME, new byte[] {(byte) scenarioId}));
    }

    private static byte[] pingWire(long session) throws PacketException {
        return PacketCodec.encode(Packet.of(MessageType.PING, CLIENT_TIME, new byte[] {1}).addressed(session, 1, 0));
    }

    private long join(Manager manager, FakeConn conn) throws PacketException {
        manager.onPacket(conn, joinWire(Scenario.ECHO.id()), Clock.now());
        return conn.lastPacket().session();
    }

    private boolean flushHasErrors(int count) {
        return collector.flush().contains("\"errors\":" + count);
    }

    @Test
    void joinWithTheRightScenarioSendsWelcomeAndNotifiesTheListener() throws PacketException {
        Manager manager = newManager(Scenario.ECHO, Manager.MAX_SESSIONS);
        FakeConn conn = new FakeConn("a");
        long session = join(manager, conn);

        Packet welcome = conn.lastPacket();
        assertEquals(MessageType.WELCOME, welcome.type());
        assertNotEquals(0, session);
        assertEquals(CLIENT_TIME, welcome.clientTime());
        assertEquals(1, welcome.seq());
        assertEquals(List.of(session), listener.joined);
    }

    @Test
    void secondJoinFromTheSameRemoteRepeatsWelcomeWithoutANewSession() throws PacketException {
        Manager manager = newManager(Scenario.ECHO, Manager.MAX_SESSIONS);
        FakeConn conn = new FakeConn("a");
        long first = join(manager, conn);
        long second = join(manager, conn);

        assertEquals(first, second);
        assertEquals(2, conn.written.size());
        assertEquals(1, listener.joined.size());
    }

    @Test
    void joinWithAWrongScenarioCountsAnErrorAndSendsNothing() throws PacketException {
        Manager manager = newManager(Scenario.ECHO, Manager.MAX_SESSIONS);
        FakeConn conn = new FakeConn("a");
        manager.onPacket(conn, joinWire(Scenario.RACING.id()), Clock.now());

        assertEquals(0, conn.written.size());
        assertTrue(flushHasErrors(1));
    }

    @Test
    void packetWithAnUnknownSessionCountsAnError() throws PacketException {
        Manager manager = newManager(Scenario.ECHO, Manager.MAX_SESSIONS);
        FakeConn conn = new FakeConn("a");
        manager.onPacket(conn, pingWire(77), Clock.now());

        assertEquals(0, listener.packets.size());
        assertTrue(flushHasErrors(1));
    }

    @Test
    void packetFromAnotherRemoteIsRejected() throws PacketException {
        Manager manager = newManager(Scenario.ECHO, Manager.MAX_SESSIONS);
        long session = join(manager, new FakeConn("owner"));
        manager.onPacket(new FakeConn("thief"), pingWire(session), Clock.now());

        assertEquals(0, listener.packets.size());
        assertTrue(flushHasErrors(1));
    }

    @Test
    void validSessionPacketReachesTheListener() throws PacketException {
        Manager manager = newManager(Scenario.ECHO, Manager.MAX_SESSIONS);
        FakeConn conn = new FakeConn("a");
        long session = join(manager, conn);
        manager.onPacket(conn, pingWire(session), Clock.now());

        assertEquals(1, listener.packets.size());
        assertArrayEquals(new byte[] {1}, listener.packets.get(0).payload());
    }

    @Test
    void malformedPacketCountsAnError() {
        Manager manager = newManager(Scenario.ECHO, Manager.MAX_SESSIONS);
        manager.onPacket(new FakeConn("a"), new byte[Protocol.HEADER_BYTES - 1], Clock.now());

        assertTrue(flushHasErrors(1));
    }

    @Test
    void closeRemovesTheSessionAndLeavesOnce() throws PacketException {
        Manager manager = newManager(Scenario.ECHO, Manager.MAX_SESSIONS);
        FakeConn conn = new FakeConn("a");
        long session = join(manager, conn);
        manager.onClose(conn);
        manager.onClose(conn);

        assertEquals(List.of(session), listener.left);
        assertTrue(conn.isClosed);
        String line = collector.flush();
        assertTrue(line.contains("\"clients\":0"), line);
        assertTrue(line.contains("\"disconnects\":1"), line);
    }

    @Test
    void removeAllEndsEverySession() throws PacketException {
        Manager manager = newManager(Scenario.ECHO, Manager.MAX_SESSIONS);
        join(manager, new FakeConn("a"));
        join(manager, new FakeConn("b"));
        manager.removeAll();

        assertEquals(2, listener.left.size());
    }

    @Test
    void joinAboveTheSessionLimitIsRefused() throws PacketException {
        Manager manager = newManager(Scenario.ECHO, 1);
        join(manager, new FakeConn("a"));
        FakeConn second = new FakeConn("b");
        manager.onPacket(second, joinWire(Scenario.ECHO.id()), Clock.now());

        assertEquals(0, second.written.size());
        assertEquals(1, listener.joined.size());
        assertTrue(flushHasErrors(1));
    }

    @Test
    void joinAtTheSessionLimitStillAnswersAKnownRemote() throws PacketException {
        Manager manager = newManager(Scenario.ECHO, 1);
        FakeConn conn = new FakeConn("a");
        long session = join(manager, conn);

        assertEquals(session, join(manager, conn));
    }

    @Test
    void sendSetsSessionSequenceAndProcessingTime() throws PacketException {
        Manager manager = newManager(Scenario.ECHO, Manager.MAX_SESSIONS);
        FakeConn conn = new FakeConn("a");
        long session = join(manager, conn);
        Packet reply = Packet.of(MessageType.PING, CLIENT_TIME, new byte[] {9});
        manager.send(session, reply, Clock.now());
        manager.send(session, reply, Clock.now());

        Packet last = conn.lastPacket();
        assertEquals(session, last.session());
        assertEquals(3, last.seq());
        assertTrue(collector.flush().contains("\"proc_us\""));
    }

    @Test
    void sendToAGoneSessionDoesNothing() {
        Manager manager = newManager(Scenario.ECHO, Manager.MAX_SESSIONS);
        manager.send(5, Packet.of(MessageType.PING, 0, new byte[0]), 0);

        assertTrue(collector.flush().contains("\"packets_out\":0"));
    }

    @Test
    void freshSessionIsNotIdle() throws PacketException {
        Manager manager = newManager(Scenario.ECHO, Manager.MAX_SESSIONS);
        join(manager, new FakeConn("a"));
        manager.removeIdle();

        assertEquals(0, listener.left.size());
    }

    @Test
    void removeIdleDropsOnlySessionsOlderThanTheIdleTimeout() throws PacketException {
        Manager manager = newManager(Scenario.ECHO, Manager.MAX_SESSIONS);
        join(manager, new FakeConn("a"));
        manager.removeIdleAt(Clock.now() + Manager.IDLE_TIMEOUT_NANOS - 1_000_000_000L);
        assertEquals(0, listener.left.size());

        manager.removeIdleAt(Clock.now() + Manager.IDLE_TIMEOUT_NANOS + 1_000_000_000L);
        assertEquals(1, listener.left.size());
    }
}
