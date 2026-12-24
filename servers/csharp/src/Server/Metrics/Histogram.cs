using System.Numerics;

namespace MpBench.Metrics;

public sealed record HistogramSnapshot(uint Max, IReadOnlyList<(int Index, long Count)> Buckets);

// The log-linear histogram of protocol/SPEC.md section 4. Record is lock-free.
public sealed class Histogram
{
    public const int SubBucketBits = 5;
    public const int SubBuckets = 1 << SubBucketBits;
    private const int ValueBits = 32;
    public const int BucketCount = SubBuckets + (ValueBits - SubBucketBits) * SubBuckets;

    private readonly long[] counts = new long[BucketCount];
    private long max;

    public static int BucketIndex(uint value)
    {
        if (value < SubBuckets) return (int)value;
        int shift = ValueBits - 1 - BitOperations.LeadingZeroCount(value) - SubBucketBits;
        return SubBuckets + shift * SubBuckets + (int)((value >> shift) & (SubBuckets - 1));
    }

    public void Record(long valueUs)
    {
        uint value = (uint)Math.Clamp(valueUs, 0, uint.MaxValue);
        Interlocked.Increment(ref counts[BucketIndex(value)]);
        long current = Interlocked.Read(ref max);
        while (value > current)
        {
            long seen = Interlocked.CompareExchange(ref max, value, current);
            if (seen == current) return;
            current = seen;
        }
    }

    // Returns the values since the previous Drain and clears them. Returns null when nothing was recorded.
    public HistogramSnapshot? Drain()
    {
        var buckets = new List<(int Index, long Count)>();
        for (int index = 0; index < counts.Length; index++)
        {
            long count = Interlocked.Exchange(ref counts[index], 0);
            if (count > 0) buckets.Add((index, count));
        }
        uint drainedMax = (uint)Interlocked.Exchange(ref max, 0);
        return buckets.Count == 0 ? null : new HistogramSnapshot(drainedMax, buckets);
    }
}
