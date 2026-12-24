package mpbench.session;

import static org.junit.jupiter.api.Assertions.assertArrayEquals;
import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.util.ArrayList;
import java.util.List;
import mpbench.metrics.Collector;
import mpbench.protocol.EventKind;
import mpbench.protocol.MessageType;
import mpbench.protocol.Packet;
import mpbench.protocol.PacketCodec;
import mpbench.protocol.PacketException;
import mpbench.protocol.Protocol;
import mpbench.protocol.Scenario;
import mpbench.transport.Clock;
import org.junit.jupiter.api.Test;

/** The reliability layer inside the session manager: duplicates, resends, ack events and expiry. */
class ReliableSessionsTest {
    private static final long MILLI = 1_000_000L;
    private static final byte[] ACK_ONLY = {(byte) EventKind.ACK.value()};
    private static final byte[] GAME_PAYLOAD = {9, 9};
    private static final int EXPLICIT_ACK_BYTES = 5;

    private static final class RecordingListener implements Listener {
        final List<Packet> packets = new ArrayList<>();
        final List<Long> left = new ArrayList<>();

        @Override
        public void onJoin(long player) {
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

    private final long[] now = {1_000_000_000L};
    private final Collector collector = new Collector(new Collector.Labels("java", "fighting"));
    private final RecordingListener listener = new RecordingListener();
    private final Manager manager = newManager();
    private final TestConn udp = new TestConn("udp-peer", true);

    private Manager newManager() {
        Manager created = new Manager(Scenario.FIGHTING, collector, Manager.MAX_SESSIONS, () -> now[0]);
        created.setListener(listener);
        return created;
    }

    private void advanceMillis(long millis) {
        now[0] += millis * MILLI;
        manager.pollReliable();
    }

    private long join(TestConn conn) throws PacketException {
        byte[] wire = PacketCodec.encode(Packet.of(MessageType.JOIN, 1, new byte[] {(byte) Scenario.FIGHTING.id()}));
        manager.onPacket(conn, wire, Clock.now());
        return conn.packet(0).session();
    }

    private void receive(TestConn conn, Packet packet) throws PacketException {
        manager.onPacket(conn, PacketCodec.encode(packet), Clock.now());
    }

    private static Packet fromClient(long session, MessageType type, boolean isReliable, long seq, byte[] payload) {
        Packet base = isReliable ? Packet.reliableOf(type, 5, payload) : Packet.of(type, 5, payload);
        return base.addressed(session, seq, 0);
    }

    private static Packet reliableInput(long session, long seq) {
        return fromClient(session, MessageType.INPUT, true, seq, GAME_PAYLOAD);
    }

    private static Packet ackEvent(long session, long seq, byte[] payload) {
        return fromClient(session, MessageType.EVENT, false, seq, payload);
    }

    private static byte[] explicitAck(long seq) {
        return new byte[] {(byte) EventKind.ACK.value(), (byte) seq, (byte) (seq >> 8), (byte) (seq >> 16), (byte) (seq >> 24)};
    }

    private void sendReliableToClient(long session) {
        manager.send(session, Packet.reliableOf(MessageType.INPUT, 5, GAME_PAYLOAD), 0);
    }

    /** Returns one counter of the metrics line. The line resets all counters. */
    private long count(String field) {
        String line = collector.flush();
        int start = line.indexOf("\"" + field + "\":") + field.length() + 3;
        int end = start;
        while (Character.isDigit(line.charAt(end))) {
            end++;
        }
        return Long.parseLong(line.substring(start, end));
    }

    @Test
    void aDuplicateReliablePacketReachesTheGameOnceAndCountsAsNothing() throws PacketException {
        long session = join(udp);
        receive(udp, reliableInput(session, 1));
        receive(udp, reliableInput(session, 1));

        assertEquals(1, listener.packets.size());
        String line = collector.flush();
        assertTrue(line.contains("\"packets_in\":2"), line);
        assertTrue(line.contains("\"errors\":0"), line);
    }

    @Test
    void aPacketOlderThanTheWindowIsADuplicate() throws PacketException {
        long session = join(udp);
        receive(udp, reliableInput(session, 100));
        receive(udp, reliableInput(session, 100 - Reliability.RECEIVE_WINDOW_SIZE));

        assertEquals(1, listener.packets.size());
    }

    @Test
    void aWebSocketSessionSkipsTheWholeLayer() throws PacketException {
        TestConn websocket = new TestConn("ws-peer", false);
        long session = join(websocket);
        receive(websocket, reliableInput(session, 1));
        receive(websocket, reliableInput(session, 1));
        sendReliableToClient(session);
        advanceMillis(10 * Protocol.RETRANSMIT_MS);

        assertEquals(2, listener.packets.size());
        assertEquals(2, websocket.written.size());
        assertEquals(0, websocket.lastPacket().ack());
    }

    @Test
    void everyPacketToAUdpSessionCarriesTheAckFields() throws PacketException {
        long session = join(udp);
        receive(udp, reliableInput(session, 1));
        receive(udp, reliableInput(session, 3));
        manager.send(session, Packet.of(MessageType.INPUT, 5, GAME_PAYLOAD), 0);

        Packet sent = udp.lastPacket();
        assertEquals(3, sent.ack());
        assertEquals(0b10, sent.ackBits());
        assertEquals(2, sent.seq());
    }

    @Test
    void aResendKeepsItsSeqAndCountsInPacketsOut() throws PacketException {
        long session = join(udp);
        sendReliableToClient(session);
        int before = udp.written.size();
        collector.flush();
        advanceMillis(Protocol.RETRANSMIT_MS);

        assertEquals(before + 1, udp.written.size());
        assertEquals(udp.packet(before - 1).seq(), udp.packet(before).seq());
        assertArrayEquals(GAME_PAYLOAD, udp.packet(before).payload());
        assertEquals(1, count("packets_out"));
    }

    @Test
    void aResendCarriesTheNewestAckFields() throws PacketException {
        long session = join(udp);
        sendReliableToClient(session);
        receive(udp, ackEvent(session, 1, ACK_ONLY));
        advanceMillis(Protocol.RETRANSMIT_MS);

        assertEquals(1, udp.lastPacket().ack());
    }

    @Test
    void theSessionEndsAfterTheResendLimitWithoutAnAck() throws PacketException {
        long session = join(udp);
        sendReliableToClient(session);
        for (int attempt = 0; attempt < Protocol.RETRANSMIT_ATTEMPTS; attempt++) {
            advanceMillis(Protocol.RETRANSMIT_MS);
        }
        assertTrue(listener.left.isEmpty());
        advanceMillis(Protocol.RETRANSMIT_MS);

        assertEquals(List.of(session), listener.left);
        assertTrue(udp.isClosed);
        assertEquals(1, count("disconnects"));
    }

    @Test
    void anAckEventFollowsAReliablePacketAfterTheAckDelay() throws PacketException {
        long session = join(udp);
        receive(udp, reliableInput(session, 1));
        advanceMillis(Protocol.ACK_DELAY_MS - 1);
        assertEquals(1, udp.written.size());

        advanceMillis(1);
        Packet ack = udp.lastPacket();
        assertEquals(2, udp.written.size());
        assertEquals(MessageType.EVENT, ack.type());
        assertEquals(0, ack.flags());
        assertArrayEquals(ACK_ONLY, ack.payload());
        assertEquals(1, ack.ack());
    }

    @Test
    void noAckEventIsSentWhenAPacketWentOutInTheMeantime() throws PacketException {
        long session = join(udp);
        receive(udp, reliableInput(session, 1));
        advanceMillis(Protocol.ACK_DELAY_MS - 1);
        manager.send(session, Packet.of(MessageType.INPUT, 5, GAME_PAYLOAD), 0);
        int before = udp.written.size();
        advanceMillis(Protocol.ACK_DELAY_MS - 1);

        assertEquals(before, udp.written.size());
    }

    @Test
    void anOldReliablePacketGetsAnExplicitAckWithItsSeq() throws PacketException {
        long session = join(udp);
        receive(udp, reliableInput(session, 100));
        receive(udp, reliableInput(session, 50));
        receive(udp, reliableInput(session, 50));
        advanceMillis(Protocol.ACK_DELAY_MS / 2);

        List<Packet> explicit = new ArrayList<>();
        for (int index = 1; index < udp.written.size(); index++) {
            Packet sent = udp.packet(index);
            if (sent.payload().length == EXPLICIT_ACK_BYTES) {
                explicit.add(sent);
            }
        }
        assertEquals(2, explicit.size());
        assertArrayEquals(explicitAck(50), explicit.get(0).payload());
        assertEquals(0, explicit.get(0).flags());
        assertEquals(2, listener.packets.size());
    }

    @Test
    void anExplicitAckFromTheClientReleasesOnePacket() throws PacketException {
        long session = join(udp);
        sendReliableToClient(session);
        long seq = udp.lastPacket().seq();
        receive(udp, ackEvent(session, 1, explicitAck(seq)));
        int before = udp.written.size();
        advanceMillis(10 * Protocol.RETRANSMIT_MS);

        assertEquals(before, udp.written.size());
    }

    @Test
    void anAckEventWithoutASeqOnlyCarriesTheHeaderFields() throws PacketException {
        long session = join(udp);
        sendReliableToClient(session);
        long seq = udp.lastPacket().seq();
        receive(udp, ackEvent(session, 1, ACK_ONLY).withAck(seq, 0));
        int before = udp.written.size();
        advanceMillis(10 * Protocol.RETRANSMIT_MS);

        assertEquals(before, udp.written.size());
        assertEquals(0, count("errors"));
    }

    @Test
    void anAckEventWithAnotherLengthIsOneErrorAndStaysAwayFromTheGame() throws PacketException {
        long session = join(udp);
        receive(udp, ackEvent(session, 1, new byte[] {(byte) EventKind.ACK.value(), 1, 2}));

        assertEquals(1, count("errors"));
        assertTrue(listener.packets.isEmpty());
    }

    @Test
    void ackEventsNeverReachTheGame() throws PacketException {
        long session = join(udp);
        receive(udp, ackEvent(session, 1, ACK_ONLY));
        receive(udp, ackEvent(session, 2, explicitAck(7)));
        receive(udp, ackEvent(session, 3, new byte[] {(byte) EventKind.CHECKSUM.value()}));

        assertEquals(1, listener.packets.size());
        assertFalse(listener.packets.get(0).payload()[0] == EventKind.ACK.value());
    }
}
