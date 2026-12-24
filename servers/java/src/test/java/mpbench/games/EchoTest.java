package mpbench.games;

import static org.junit.jupiter.api.Assertions.assertArrayEquals;
import static org.junit.jupiter.api.Assertions.assertEquals;

import java.util.ArrayList;
import java.util.List;
import mpbench.match.PlayerOutput;
import mpbench.protocol.MessageType;
import mpbench.protocol.Packet;
import org.junit.jupiter.api.Test;

class EchoTest {
    private static final long PLAYER = 4;
    private static final long CLIENT_TIME = 99;
    private static final long RECEIVE_TIME = 123;

    private static final class FakeOutput implements PlayerOutput {
        final List<Packet> sent = new ArrayList<>();
        final List<Long> receivers = new ArrayList<>();
        final List<Long> arrivalTimes = new ArrayList<>();

        @Override
        public void send(long player, Packet packet, long recvAt) {
            receivers.add(player);
            sent.add(packet);
            arrivalTimes.add(recvAt);
        }

        @Override
        public void reject(long player, String reason) {
            throw new AssertionError("echo never rejects");
        }
    }

    @Test
    void sendsThePingBackWithSameTimeAndPayload() {
        FakeOutput output = new FakeOutput();
        byte[] payload = {1, 2, 3};
        new Echo(output).onPacket(PLAYER, Packet.of(MessageType.PING, CLIENT_TIME, payload), RECEIVE_TIME);

        assertEquals(List.of(PLAYER), output.receivers);
        assertEquals(List.of(RECEIVE_TIME), output.arrivalTimes);
        assertEquals(MessageType.PING, output.sent.get(0).type());
        assertEquals(CLIENT_TIME, output.sent.get(0).clientTime());
        assertArrayEquals(payload, output.sent.get(0).payload());
    }

    @Test
    void ignoresPacketsThatAreNotPings() {
        FakeOutput output = new FakeOutput();
        new Echo(output).onPacket(PLAYER, Packet.of(MessageType.INPUT, CLIENT_TIME, new byte[0]), RECEIVE_TIME);
        assertEquals(0, output.sent.size());
    }
}
