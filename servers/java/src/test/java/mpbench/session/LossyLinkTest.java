package mpbench.session;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.junit.jupiter.api.Assertions.fail;

import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.Random;
import mpbench.metrics.Collector;
import mpbench.protocol.EventKind;
import mpbench.protocol.MessageType;
import mpbench.protocol.Packet;
import mpbench.protocol.PacketCodec;
import mpbench.protocol.PacketException;
import mpbench.protocol.Scenario;
import mpbench.transport.Clock;
import org.junit.jupiter.api.Test;

/**
 * With 5% loss in both directions every reliable message arrives exactly once and nobody disconnects.
 * One message each step is 100 packets each second in each direction. The ack_bits field covers
 * 32 packets, so a much higher rate would stop an ack for a packet that was lost twice.
 */
class LossyLinkTest {
    private static final double LOSS_RATE = 0.05;
    private static final long SEED = 20260101;
    private static final int MESSAGES_PER_DIRECTION = 2000;
    private static final int MAX_STEPS = 4000;
    private static final int CLIENT_COUNT = 2;
    private static final long STEP_NANOS = 10_000_000L;
    private static final int MESSAGE_PAYLOAD_BYTES = 4;
    private static final int EXPLICIT_ACK_BYTES = 5;

    private static final class RecordingListener implements Listener {
        final Map<Long, Map<Integer, Integer>> received = new HashMap<>();
        final List<Long> left = new ArrayList<>();

        @Override
        public void onJoin(long player) {
        }

        @Override
        public void onPacket(long player, Packet packet, long recvAt) {
            received.computeIfAbsent(player, key -> new HashMap<>()).merge(readIndex(packet), 1, Integer::sum);
        }

        @Override
        public void onLeave(long player) {
            left.add(player);
        }
    }

    /** The link loses packets in both directions. */
    private static final class Link {
        private final Random random = new Random(SEED);
        int dropped;

        boolean drops() {
            boolean isDropped = random.nextDouble() < LOSS_RATE;
            if (isDropped) {
                dropped++;
            }
            return isDropped;
        }
    }

    /** A client with its own reliability state. */
    private final class Client {
        private final TestConn conn = new TestConn("client-" + clients.size(), true);
        private final Reliability reliability = new Reliability(() -> now[0]);
        private final Map<Integer, Integer> received = new HashMap<>();
        private long session;

        void join() throws PacketException {
            byte[] join = PacketCodec.encode(Packet.of(MessageType.JOIN, 1, new byte[] {(byte) Scenario.FIGHTING.id()}));
            manager.onPacket(conn, join, Clock.now());
            session = conn.packet(0).session();
            conn.written.clear();
        }

        void sendMessage(int index) throws PacketException {
            transmit(reliability.stamp(message(index).addressed(session, 0, 0)));
        }

        private void transmit(Packet packet) throws PacketException {
            if (!link.drops()) {
                manager.onPacket(conn, PacketCodec.encode(packet), Clock.now());
            }
        }

        void receiveAll() throws PacketException {
            for (byte[] wire : new ArrayList<>(conn.written)) {
                receive(PacketCodec.decode(wire));
            }
            conn.written.clear();
        }

        private void receive(Packet packet) {
            boolean isNew = reliability.onReceive(packet);
            boolean isAckEvent = packet.type() == MessageType.EVENT && packet.payload()[0] == EventKind.ACK.value();
            if (isAckEvent && packet.payload().length == EXPLICIT_ACK_BYTES) {
                reliability.release(readSeq(packet.payload()));
            }
            if (isNew && !isAckEvent) {
                received.merge(readIndex(packet), 1, Integer::sum);
            }
        }

        void service() throws PacketException {
            Reliability.PollResult result = reliability.poll();
            assertFalse(result.expired(), "client session expired");
            for (Packet resend : result.resends()) {
                transmit(resend);
            }
            for (long seq : result.explicitAcks()) {
                transmit(reliability.stamp(ackEvent(explicitAck(seq))));
            }
            if (result.sendAck()) {
                transmit(reliability.stamp(ackEvent(new byte[] {(byte) EventKind.ACK.value()})));
            }
        }

        private Packet ackEvent(byte[] payload) {
            return Packet.of(MessageType.EVENT, 0, payload).addressed(session, 0, 0);
        }
    }

    private final long[] now = {1_000_000_000L};
    private final Link link = new Link();
    private final RecordingListener listener = new RecordingListener();
    private final Collector collector = new Collector(new Collector.Labels("java", "fighting"));
    private final Manager manager = newManager();
    private final List<Client> clients = new ArrayList<>();

    private Manager newManager() {
        Manager created = new Manager(Scenario.FIGHTING, collector, Manager.MAX_SESSIONS, () -> now[0]);
        created.setListener(listener);
        return created;
    }

    private static Packet message(int index) {
        byte[] payload = {(byte) index, (byte) (index >> 8), (byte) (index >> 16), (byte) (index >> 24)};
        return Packet.reliableOf(MessageType.INPUT, 0, payload);
    }

    private static int readIndex(Packet packet) {
        byte[] payload = packet.payload();
        if (payload.length != MESSAGE_PAYLOAD_BYTES) {
            fail("game packet with " + payload.length + " bytes");
        }
        return (payload[0] & 0xFF) | (payload[1] & 0xFF) << 8 | (payload[2] & 0xFF) << 16 | (payload[3] & 0xFF) << 24;
    }

    private static long readSeq(byte[] ackPayload) {
        return (ackPayload[1] & 0xFFL) | (ackPayload[2] & 0xFFL) << 8
                | (ackPayload[3] & 0xFFL) << 16 | (ackPayload[4] & 0xFFL) << 24;
    }

    private static byte[] explicitAck(long seq) {
        return new byte[] {(byte) EventKind.ACK.value(), (byte) seq, (byte) (seq >> 8), (byte) (seq >> 16), (byte) (seq >> 24)};
    }

    private void step(int stepNumber) throws PacketException {
        now[0] += STEP_NANOS;
        if (stepNumber < MESSAGES_PER_DIRECTION) {
            for (Client client : clients) {
                client.sendMessage(stepNumber);
                manager.send(client.session, message(stepNumber), 0);
            }
        }
        for (Client client : clients) {
            client.receiveAll();
            client.service();
        }
        manager.pollReliable();
    }

    private boolean isDone() {
        for (Client client : clients) {
            boolean clientDone = client.received.size() == MESSAGES_PER_DIRECTION;
            boolean serverDone = listener.received.getOrDefault(client.session, Map.of()).size() == MESSAGES_PER_DIRECTION;
            if (!clientDone || !serverDone) {
                return false;
            }
        }
        return true;
    }

    private static void assertEachIndexOnce(String receiver, Map<Integer, Integer> counts) {
        assertEquals(MESSAGES_PER_DIRECTION, counts.size(), receiver + " got too few messages");
        counts.forEach((index, count) -> assertEquals(1, count, receiver + " got message " + index + " more than once"));
    }

    @Test
    void everyReliableMessageArrivesOnceWithFivePercentLoss() throws PacketException {
        for (int number = 0; number < CLIENT_COUNT; number++) {
            Client client = new Client();
            clients.add(client);
            client.join();
        }
        for (int stepNumber = 0; stepNumber < MAX_STEPS && !isDone(); stepNumber++) {
            step(stepNumber);
        }

        assertTrue(link.dropped > 0, "the link dropped no packet, the test proves nothing");
        for (Client client : clients) {
            assertEachIndexOnce("client", client.received);
            assertEachIndexOnce("server", listener.received.get(client.session));
        }
        assertTrue(listener.left.isEmpty());
        String line = collector.flush();
        assertTrue(line.contains("\"disconnects\":0"), line);
        assertTrue(line.contains("\"errors\":0"), line);
    }
}
