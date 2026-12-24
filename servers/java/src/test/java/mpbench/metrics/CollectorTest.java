package mpbench.metrics;

import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;

import org.junit.jupiter.api.Test;

class CollectorTest {
    private static Collector newCollector() {
        return new Collector(new Collector.Labels("java", "echo"));
    }

    @Test
    void flushWritesCountersAndResetsThem() {
        Collector collector = newCollector();
        collector.addClients(2);
        collector.addPacketIn(40);
        collector.addPacketOut(31);
        collector.addError();
        collector.addDesync();
        collector.addDisconnect();
        collector.recordProc(5);

        String first = collector.flush();
        assertTrue(first.contains("\"source\":\"server\""), first);
        assertTrue(first.contains("\"lang\":\"java\""), first);
        assertTrue(first.contains("\"scenario\":\"echo\""), first);
        assertTrue(first.contains("\"clients\":2"), first);
        assertTrue(first.contains("\"packets_in\":1,\"packets_out\":1,\"bytes_in\":40,\"bytes_out\":31"), first);
        assertTrue(first.contains("\"desyncs\":1"), first);
        assertTrue(first.contains("\"errors\":1,\"disconnects\":1"), first);
        assertTrue(first.contains("\"proc_us\":{\"max\":5,\"b\":[[5,1]]}"), first);

        String second = collector.flush();
        assertTrue(second.contains("\"clients\":2"), "clients is a gauge: " + second);
        assertTrue(second.contains("\"packets_in\":0"), second);
        assertTrue(second.contains("\"desyncs\":0"), second);
        assertFalse(second.contains("proc_us"), second);
    }

    @Test
    void flushHasEveryRequiredField() {
        String line = newCollector().flush();
        String[] fields = {"ts_ms", "interval_ms", "source", "lang", "scenario", "clients", "packets_in",
            "packets_out", "bytes_in", "bytes_out", "fanout_in", "desyncs", "errors", "disconnects", "cpu_usec", "mem_bytes",
            "mem_source", "heap_bytes", "gc_count", "gc_pause_max_us", "gc_pause_total_us"};
        for (String field : fields) {
            assertTrue(line.contains("\"" + field + "\":"), "missing " + field + " in " + line);
        }
        assertTrue(line.contains("\"mem_source\":\"process\"") || line.contains("\"mem_source\":\"cgroup\""), line);
    }
}
