package mpbench.metrics;

import java.util.concurrent.atomic.AtomicLong;
import java.util.concurrent.atomic.LongAdder;
import mpbench.applog.JsonObject;

/**
 * Gathers the counters and the {@code proc_us} histogram of a server. Every method is safe for concurrent use.
 * {@link #flush()} returns the metrics line of SPEC section 4 for the time since the previous flush.
 */
public final class Collector {
    public static final String SOURCE_SERVER = "server";

    /** The names that a line carries. */
    public record Labels(String lang, String scenario) {
    }

    private final Labels labels;
    private final AtomicLong clients = new AtomicLong();
    private final LongAdder packetsIn = new LongAdder();
    private final LongAdder packetsOut = new LongAdder();
    private final LongAdder bytesIn = new LongAdder();
    private final LongAdder bytesOut = new LongAdder();
    private final LongAdder desyncs = new LongAdder();
    private final LongAdder errors = new LongAdder();
    private final LongAdder disconnects = new LongAdder();
    private final Histogram proc = new Histogram();
    private final ProcessSampler sampler = new ProcessSampler();
    private long lastFlushMillis = System.currentTimeMillis();

    public Collector(Labels labels) {
        this.labels = labels;
    }

    public void addClients(long delta) {
        clients.addAndGet(delta);
    }

    public void addError() {
        errors.increment();
    }

    /** Counts a checksum or result mismatch between two players of a fighting match. */
    public void addDesync() {
        desyncs.increment();
    }

    public void addDisconnect() {
        disconnects.increment();
    }

    public void recordProc(long us) {
        proc.record(us);
    }

    public void addPacketIn(int byteCount) {
        packetsIn.increment();
        bytesIn.add(byteCount);
    }

    public void addPacketOut(int byteCount) {
        packetsOut.increment();
        bytesOut.add(byteCount);
    }

    /** Returns the values since the previous flush as one JSON line (without the line break) and resets them. */
    public synchronized String flush() {
        long nowMillis = System.currentTimeMillis();
        ProcessSampler.Sample sample = sampler.sample();
        JsonObject line = new JsonObject()
                .put("ts_ms", nowMillis)
                .put("interval_ms", nowMillis - lastFlushMillis)
                .put("source", SOURCE_SERVER)
                .put("lang", labels.lang())
                .put("scenario", labels.scenario())
                .put("clients", clients.get())
                .put("packets_in", packetsIn.sumThenReset())
                .put("packets_out", packetsOut.sumThenReset())
                .put("bytes_in", bytesIn.sumThenReset())
                .put("bytes_out", bytesOut.sumThenReset())
                .put("fanout_in", 0L)
                .put("desyncs", desyncs.sumThenReset())
                .put("errors", errors.sumThenReset())
                .put("disconnects", disconnects.sumThenReset())
                .put("cpu_usec", sample.cpuUsec())
                .put("mem_bytes", sample.memBytes())
                .put("mem_source", sample.memSource())
                .put("heap_bytes", sample.heapBytes())
                .put("gc_count", sample.gc().count())
                .put("gc_pause_max_us", sample.gc().maxUs())
                .put("gc_pause_total_us", sample.gc().totalUs());
        Summary procSummary = proc.drain();
        if (procSummary.total() > 0) {
            line.putRaw("proc_us", procSummary.toJson());
        }
        lastFlushMillis = nowMillis;
        return line.toString();
    }
}
