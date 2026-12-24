package mpbench.metrics;

import java.util.concurrent.atomic.AtomicLong;
import java.util.concurrent.atomic.AtomicLongArray;

/**
 * The log-linear histogram of SPEC section 4. It records values in microseconds without a lock.
 * {@link #drain()} returns the counts since the previous drain and clears them.
 */
public final class Histogram {
    private static final int SUB_BUCKET_BITS = 5;
    public static final int SUB_BUCKETS = 1 << SUB_BUCKET_BITS;
    private static final int VALUE_BITS = 32;
    public static final int BUCKET_COUNT = SUB_BUCKETS + (VALUE_BITS - SUB_BUCKET_BITS) * SUB_BUCKETS;
    private static final long MAX_VALUE = 0xFFFF_FFFFL;

    private final AtomicLongArray counts = new AtomicLongArray(BUCKET_COUNT);
    private final AtomicLong max = new AtomicLong();

    /** The bucket index of a value from 0 to 2^32 - 1. */
    public static int bucketIndex(long value) {
        if (value < SUB_BUCKETS) {
            return (int) value;
        }
        int highestBit = Long.SIZE - 1 - Long.numberOfLeadingZeros(value);
        int shift = highestBit - SUB_BUCKET_BITS;
        return SUB_BUCKETS + shift * SUB_BUCKETS + (int) ((value >> shift) & (SUB_BUCKETS - 1));
    }

    /** The lowest value of a bucket. */
    public static long bucketLowerBound(int index) {
        if (index < SUB_BUCKETS) {
            return index;
        }
        int shift = (index - SUB_BUCKETS) / SUB_BUCKETS;
        int sub = (index - SUB_BUCKETS) % SUB_BUCKETS;
        return (long) (SUB_BUCKETS + sub) << shift;
    }

    /** Records a value. A value below 0 counts as 0 and a value above 2^32 - 1 counts as 2^32 - 1. */
    public void record(long valueUs) {
        long value = Math.min(Math.max(valueUs, 0), MAX_VALUE);
        counts.incrementAndGet(bucketIndex(value));
        max.accumulateAndGet(value, Math::max);
    }

    public Summary drain() {
        long[] drained = new long[BUCKET_COUNT];
        for (int index = 0; index < BUCKET_COUNT; index++) {
            drained[index] = counts.getAndSet(index, 0);
        }
        return new Summary(max.getAndSet(0), drained);
    }
}
