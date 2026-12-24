package mpbench.metrics;

import mpbench.applog.JsonObject;

/** The drained counts of a {@link Histogram}. */
public record Summary(long max, long[] counts) {

    public long total() {
        long total = 0;
        for (long count : counts) {
            total += count;
        }
        return total;
    }

    /** The lowest value of the bucket that holds quantile q (0 to 1). */
    public long quantile(double q) {
        long total = total();
        if (total == 0) {
            return 0;
        }
        long target = (long) Math.ceil(q * total);
        long seen = 0;
        for (int index = 0; index < counts.length; index++) {
            seen += counts[index];
            if (counts[index] > 0 && seen >= target) {
                return Histogram.bucketLowerBound(index);
            }
        }
        return max;
    }

    /** The JSON form of SPEC section 4: {@code {"max": n, "b": [[index, count], ...]}}. */
    public String toJson() {
        StringBuilder buckets = new StringBuilder("[");
        for (int index = 0; index < counts.length; index++) {
            if (counts[index] == 0) {
                continue;
            }
            if (buckets.length() > 1) {
                buckets.append(',');
            }
            buckets.append('[').append(index).append(',').append(counts[index]).append(']');
        }
        return new JsonObject().put("max", max).putRaw("b", buckets.append(']').toString()).toString();
    }
}
