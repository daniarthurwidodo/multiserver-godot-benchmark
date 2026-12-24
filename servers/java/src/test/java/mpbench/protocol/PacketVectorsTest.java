package mpbench.protocol;

import static org.junit.jupiter.api.Assertions.assertArrayEquals;
import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.io.IOException;
import java.util.HexFormat;
import java.util.List;
import java.util.Map;
import org.junit.jupiter.api.Test;

class PacketVectorsTest {
    private static final HexFormat HEX = HexFormat.of();
    private static final int EXPECTED_MINIMUM_VECTORS = 20;

    @SuppressWarnings("unchecked")
    private static List<Map<String, Object>> loadVectors() throws IOException {
        return (List<Map<String, Object>>) ProtocolFiles.readJson("vectors/packets.json");
    }

    @Test
    void everyVectorDecodesAndEncodesAsTheFileSays() throws IOException {
        List<Map<String, Object>> vectors = loadVectors();
        assertTrue(vectors.size() >= EXPECTED_MINIMUM_VECTORS, "vector file is too small: " + vectors.size());
        for (Map<String, Object> vector : vectors) {
            String name = (String) vector.get("name");
            byte[] wire = HEX.parseHex((String) vector.get("hex"));
            if ((Boolean) vector.get("valid")) {
                checkValid(name, wire, vector);
            } else {
                checkInvalid(name, wire, (String) vector.get("error"));
            }
        }
    }

    @SuppressWarnings("unchecked")
    private static void checkValid(String name, byte[] wire, Map<String, Object> vector) {
        Map<String, Object> expected = (Map<String, Object>) vector.get("packet");
        try {
            Packet decoded = PacketCodec.decode(wire);
            assertEquals(number(expected, "version"), decoded.version(), name + " version");
            assertEquals(expected.get("type"), decoded.type().label(), name + " type");
            assertEquals(number(expected, "flags"), decoded.flags(), name + " flags");
            assertEquals(number(expected, "session"), decoded.session(), name + " session");
            assertEquals(number(expected, "seq"), decoded.seq(), name + " seq");
            assertEquals(number(expected, "ack"), decoded.ack(), name + " ack");
            assertEquals(number(expected, "ack_bits"), decoded.ackBits(), name + " ack_bits");
            assertEquals(Long.parseUnsignedLong((String) expected.get("client_time")), decoded.clientTime(),
                    name + " client_time");
            assertEquals(number(expected, "server_proc_us"), decoded.serverProcUs(), name + " server_proc_us");
            assertArrayEquals(HEX.parseHex((String) expected.get("payload_hex")), decoded.payload(), name + " payload");
            assertArrayEquals(wire, PacketCodec.encode(decoded), name + " encode");
        } catch (PacketException error) {
            throw new AssertionError(name + " should be valid but failed with " + error.reason().code(), error);
        }
    }

    private static void checkInvalid(String name, byte[] wire, String expectedError) {
        PacketException error = assertThrows(PacketException.class, () -> PacketCodec.decode(wire), name);
        assertEquals(expectedError, error.reason().code(), name + " error");
    }

    private static long number(Map<String, Object> packet, String key) {
        return (Long) packet.get(key);
    }

    @Test
    void u64ClientTimeKeepsAllBits() throws PacketException {
        Packet packet = Packet.of(MessageType.PING, -1L, new byte[0]).addressed(1, 1, 0);
        Packet decoded = PacketCodec.decode(PacketCodec.encode(packet));
        assertEquals("18446744073709551615", Long.toUnsignedString(decoded.clientTime()));
    }

    @Test
    void u32FieldsAreNeverNegative() throws PacketException {
        Packet packet = Packet.of(MessageType.PING, 0, new byte[0]).addressed(0xFFFF_FFFFL, 0x8000_0000L, 0xFFFF_FFFFL);
        Packet decoded = PacketCodec.decode(PacketCodec.encode(packet));
        assertEquals(0xFFFF_FFFFL, decoded.session());
        assertEquals(0x8000_0000L, decoded.seq());
        assertFalse(decoded.serverProcUs() < 0);
    }

    @Test
    void encodeRejectsAReservedFlagAndAWrongJoinPayload() {
        Packet fragment = new Packet(Protocol.VERSION, MessageType.PING, Protocol.FLAG_FRAGMENT, 1, 1, 0, 0, 0, 0, new byte[0]);
        assertThrows(PacketException.class, () -> PacketCodec.encode(fragment));
        Packet badJoin = Packet.of(MessageType.JOIN, 0, new byte[2]);
        assertThrows(PacketException.class, () -> PacketCodec.encode(badJoin));
    }
}
