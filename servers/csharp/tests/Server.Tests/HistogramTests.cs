using MpBench.Metrics;

namespace MpBench.Tests;

public class HistogramTests
{
    // Each index follows the formula of protocol/SPEC.md section 4: 32 + (msb - 5) * 32 + ((v >> (msb - 5)) & 31).
    [Theory]
    [InlineData(0u, 0)]
    [InlineData(1u, 1)]
    [InlineData(31u, 31)]
    [InlineData(32u, 32)]
    [InlineData(33u, 33)]
    [InlineData(63u, 63)]
    [InlineData(64u, 64)]
    [InlineData(65u, 64)]
    [InlineData(66u, 65)]
    [InlineData(127u, 95)]
    [InlineData(128u, 96)]
    [InlineData(1000u, 190)]
    [InlineData(1_000_000u, 509)]
    [InlineData(uint.MaxValue, 895)]
    public void BucketIndexFollowsTheFormula(uint value, int expected)
    {
        Assert.Equal(expected, Histogram.BucketIndex(value));
    }

    [Fact]
    public void BucketCountCoversTheLargestIndex()
    {
        Assert.Equal(896, Histogram.BucketCount);
        Assert.Equal(Histogram.BucketCount - 1, Histogram.BucketIndex(uint.MaxValue));
    }

    [Fact]
    public void DrainReturnsCountsAndMaxThenClears()
    {
        var histogram = new Histogram();
        histogram.Record(10);
        histogram.Record(10);
        histogram.Record(1000);
        histogram.Record(-5);
        var snapshot = histogram.Drain();
        Assert.NotNull(snapshot);
        Assert.Equal(1000u, snapshot!.Max);
        Assert.Equal([(0, 1L), (10, 2L), (190, 1L)], snapshot.Buckets);
        Assert.Null(histogram.Drain());
    }
}
