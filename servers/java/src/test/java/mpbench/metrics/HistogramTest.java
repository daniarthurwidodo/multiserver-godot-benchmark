package mpbench.metrics;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertTrue;

import org.junit.jupiter.api.Test;

class HistogramTest {
    private static final long MAX_U32 = 0xFFFF_FFFFL;
    private static final long SAMPLE_COUNT = 1000;

    /** Each pair is computed by hand from the formula of SPEC section 4. */
    @Test
    void bucketIndexFollowsTheFormulaOfTheSpec() {
        long[][] valueAndIndex = {
            {0, 0}, {1, 1}, {31, 31},
            {32, 32}, {33, 33}, {63, 63},
            {64, 64}, {65, 64}, {66, 65}, {100, 82},
            {1000, 190}, {99_999, 400},
            {1L << 20, 512},
            {MAX_U32, 895},
        };
        for (long[] pair : valueAndIndex) {
            assertEquals((int) pair[1], Histogram.bucketIndex(pair[0]), "value " + pair[0]);
        }
    }

    @Test
    void bucketCountCoversTheLargestIndex() {
        assertEquals(896, Histogram.BUCKET_COUNT);
        assertEquals(Histogram.BUCKET_COUNT - 1, Histogram.bucketIndex(MAX_U32));
    }

    @Test
    void lowerBoundIsWithinThreePercentOfTheValue() {
        long[] samples = {0, 1, 31, 32, 33, 63, 64, 100, 1000, 99_999, 1L << 20, MAX_U32};
        for (long value : samples) {
            long lower = Histogram.bucketLowerBound(Histogram.bucketIndex(value));
            assertTrue(lower <= value, "lower bound above value " + value);
            assertTrue(value - lower <= value / (double) Histogram.SUB_BUCKETS, "bound too far for " + value);
        }
    }

    @Test
    void quantileUsesTheLowestValueOfTheBucket() {
        Histogram histogram = new Histogram();
        for (long value = 1; value <= SAMPLE_COUNT; value++) {
            histogram.record(value);
        }
        Summary summary = histogram.drain();
        assertEquals(SAMPLE_COUNT, summary.total());
        assertEquals(SAMPLE_COUNT, summary.max());
        long p99 = summary.quantile(0.99);
        assertTrue(p99 >= 960 && p99 <= 990, "p99 " + p99);
    }

    @Test
    void jsonListsOnlyBucketsWithACount() {
        Histogram histogram = new Histogram();
        histogram.record(5);
        histogram.record(5);
        histogram.record(100);
        assertEquals("{\"max\":100,\"b\":[[5,2],[82,1]]}", histogram.drain().toJson());
    }

    @Test
    void drainClearsTheCounts() {
        Histogram histogram = new Histogram();
        histogram.record(7);
        histogram.drain();
        Summary second = histogram.drain();
        assertEquals(0, second.total());
        assertEquals(0, second.max());
    }

    @Test
    void recordClampsOutOfRangeValues() {
        Histogram histogram = new Histogram();
        histogram.record(-5);
        histogram.record(1L << 40);
        Summary summary = histogram.drain();
        assertEquals(2, summary.total());
        assertEquals(MAX_U32, summary.max());
    }
}
