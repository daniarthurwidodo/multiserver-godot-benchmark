package mpbench.games;

import static org.junit.jupiter.api.Assertions.assertArrayEquals;
import static org.junit.jupiter.api.Assertions.assertEquals;

import java.util.ArrayList;
import java.util.List;
import mpbench.match.PlayerOutput;
import mpbench.protocol.MessageType;
import mpbench.protocol.Packet;
import mpbench.protocol.Protocol;
import org.junit.jupiter.api.Test;

class RoomTest {
    private static final long CLIENT_TIME = 777;
    private static final long RECEIVE_TIME = 5_000;
    private static final long FIRST = 1;
    private static final long SECOND = 2;
    private static final long THIRD = 3;

    private record Sent(long player, Packet packet, long recvAt) {
    }

    private static final class FakeOutput implements PlayerOutput {
        final List<Sent> sent = new ArrayList<>();
        final List<String> reasons = new ArrayList<>();

        @Override
        public void send(long player, Packet packet, long recvAt) {
            sent.add(new Sent(player, packet, recvAt));
        }

        @Override
        public void reject(long player, String reason) {
            reasons.add(reason);
        }

        List<Long> receivers() {
            return sent.stream().map(Sent::player).toList();
        }
    }

    private static Room roomWith(FakeOutput output, long... players) {
        Room room = new Room(output);
        for (long player : players) {
            room.onJoin(player);
        }
        return room;
    }

    private static Packet ping(byte[] payload) {
        return Packet.of(MessageType.PING, CLIENT_TIME, payload);
    }

    @Test
    void sendsToEveryMemberInJoinOrderIncludingTheSender() {
        FakeOutput output = new FakeOutput();
        Room room = roomWith(output, FIRST, SECOND, THIRD);
        byte[] payload = {0, 0, 0, (byte) SECOND, 9, 9};
        room.onPacket(SECOND, ping(payload), RECEIVE_TIME);

        assertEquals(List.of(FIRST, SECOND, THIRD), output.receivers());
        for (Sent item : output.sent) {
            assertEquals(MessageType.PING, item.packet().type());
            assertEquals(CLIENT_TIME, item.packet().clientTime());
            assertArrayEquals(payload, item.packet().payload());
            assertEquals(RECEIVE_TIME, item.recvAt());
        }
    }

    @Test
    void dropsAShortPayloadAndReportsOneError() {
        FakeOutput output = new FakeOutput();
        Room room = roomWith(output, FIRST, SECOND);
        room.onPacket(FIRST, ping(new byte[Protocol.ROOM_SENDER_BYTES - 1]), RECEIVE_TIME);

        assertEquals(0, output.sent.size());
        assertEquals(1, output.reasons.size());
    }

    @Test
    void acceptsAPayloadOfExactlyTheSenderBytes() {
        FakeOutput output = new FakeOutput();
        Room room = roomWith(output, FIRST);
        room.onPacket(FIRST, ping(new byte[Protocol.ROOM_SENDER_BYTES]), RECEIVE_TIME);

        assertEquals(1, output.sent.size());
        assertEquals(0, output.reasons.size());
    }

    @Test
    void ignoresPacketsThatAreNotPings() {
        FakeOutput output = new FakeOutput();
        Room room = roomWith(output, FIRST);
        room.onPacket(FIRST, Packet.of(MessageType.WELCOME, CLIENT_TIME, new byte[0]), RECEIVE_TIME);

        assertEquals(0, output.sent.size());
        assertEquals(0, output.reasons.size());
    }

    @Test
    void stopsDeliveryToAPlayerThatLeft() {
        FakeOutput output = new FakeOutput();
        Room room = roomWith(output, FIRST, SECOND, THIRD);
        room.onLeave(SECOND);
        room.onLeave(SECOND);
        room.onPacket(FIRST, ping(new byte[Protocol.ROOM_SENDER_BYTES]), RECEIVE_TIME);

        assertEquals(List.of(FIRST, THIRD), output.receivers());
    }
}
