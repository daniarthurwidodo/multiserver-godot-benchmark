package mpbench.protocol;

import static org.junit.jupiter.api.Assertions.assertEquals;

import java.io.IOException;
import java.util.Map;
import org.junit.jupiter.api.Test;

class ConstantsTest {
    @Test
    @SuppressWarnings("unchecked")
    void constantsMatchConstantsJson() throws IOException {
        Map<String, Object> json = (Map<String, Object>) ProtocolFiles.readJson("constants.json");
        assertEquals((long) Protocol.VERSION, json.get("protocol_version"));
        assertEquals((long) Protocol.HEADER_BYTES, json.get("header_bytes"));
        assertEquals((long) Protocol.MAX_PACKET_BYTES, json.get("max_packet_bytes"));
        assertEquals((long) Protocol.JOIN_PAYLOAD_BYTES, json.get("join_payload_bytes"));
        assertEquals((long) Protocol.WELCOME_PAYLOAD_BYTES, json.get("welcome_payload_bytes"));
        assertEquals((long) Protocol.ROOM_SIZE, json.get("room_size"));
        assertEquals((long) Protocol.ROOM_SENDER_BYTES, json.get("room_sender_bytes"));
        assertEquals((long) mpbench.metrics.Histogram.SUB_BUCKETS, json.get("histogram_sub_buckets"));

        Map<String, Object> types = (Map<String, Object>) json.get("message_types");
        for (MessageType type : MessageType.values()) {
            assertEquals((long) type.value(), types.get(type.label()), type.label());
        }
        Map<String, Object> flags = (Map<String, Object>) json.get("flags");
        assertEquals((long) Protocol.FLAG_RELIABLE, flags.get("reliable"));
        assertEquals((long) Protocol.FLAG_FRAGMENT, flags.get("fragment"));
        Map<String, Object> scenarios = (Map<String, Object>) json.get("scenarios");
        for (Scenario scenario : Scenario.values()) {
            assertEquals((long) scenario.id(), scenarios.get(scenario.label()), scenario.label());
        }
    }
}
