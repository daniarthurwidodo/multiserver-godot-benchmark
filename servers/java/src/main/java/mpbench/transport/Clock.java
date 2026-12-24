package mpbench.transport;

/** Monotonic nanoseconds. A packet gets its arrival stamp from here. The value is always above 0. */
public final class Clock {
    private static final long START_NANOS = System.nanoTime();

    private Clock() {
    }

    public static long now() {
        return System.nanoTime() - START_NANOS + 1;
    }
}
