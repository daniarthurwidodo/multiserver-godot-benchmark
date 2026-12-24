package mpbench.applog;

import java.util.function.LongSupplier;

/**
 * Lets a hot path log a repeated problem without slowing down or filling the disk.
 * It passes five lines each second. The next line that passes tells how many it dropped.
 */
public final class Limiter {
    public static final int MAX_LINES_PER_WINDOW = 5;
    private static final long WINDOW_NANOS = 1_000_000_000L;

    private final LongSupplier nanoClock;
    private long windowStart;
    private boolean hasWindow;
    private int used;
    private long suppressed;

    public Limiter() {
        this(System::nanoTime);
    }

    public Limiter(LongSupplier nanoClock) {
        this.nanoClock = nanoClock;
    }

    /** Logs at WARN level when the limit allows it. */
    public void warn(String message, Object... fields) {
        long dropped = take();
        if (dropped < 0) {
            return;
        }
        if (dropped == 0) {
            Log.warn(message, fields);
            return;
        }
        Object[] withDropped = java.util.Arrays.copyOf(fields, fields.length + 2);
        withDropped[fields.length] = "suppressed_since_last_log";
        withDropped[fields.length + 1] = dropped;
        Log.warn(message, withDropped);
    }

    /** Returns the number of dropped lines to report, or -1 when this line must be dropped. */
    private synchronized long take() {
        long now = nanoClock.getAsLong();
        if (!hasWindow || now - windowStart >= WINDOW_NANOS) {
            windowStart = now;
            hasWindow = true;
            used = 0;
        }
        if (used >= MAX_LINES_PER_WINDOW) {
            suppressed++;
            return -1;
        }
        used++;
        long dropped = suppressed;
        suppressed = 0;
        return dropped;
    }
}
