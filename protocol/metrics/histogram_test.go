package metrics

import (
	"encoding/json"
	"testing"
)

func TestBucketIndexRoundTrip(t *testing.T) {
	samples := []uint32{0, 1, 31, 32, 33, 63, 64, 100, 1000, 99999, 1 << 20, 1<<32 - 1}
	for _, value := range samples {
		index := bucketIndex(value)
		if index < 0 || index >= bucketCount {
			t.Fatalf("value %d: index %d out of range", value, index)
		}
		lower := bucketLowerBound(index)
		if lower > value || float64(value-lower) > float64(value)/subBuckets {
			t.Fatalf("value %d: lower bound %d too far", value, lower)
		}
	}
}

func TestQuantileAndJSON(t *testing.T) {
	var histogram Histogram
	for value := int64(1); value <= 1000; value++ {
		histogram.Record(value)
	}
	summary := histogram.Drain()
	if summary.Total() != 1000 || summary.Max != 1000 {
		t.Fatalf("total %d max %d", summary.Total(), summary.Max)
	}
	p99 := summary.Quantile(0.99)
	if p99 < 960 || p99 > 990 {
		t.Fatalf("p99 %d not near 990", p99)
	}
	encoded, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Summary
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded != summary {
		t.Fatalf("JSON round trip differs")
	}
	drained := histogram.Drain()
	if drained.Total() != 0 {
		t.Fatalf("drain did not reset")
	}
}

func TestRecordClampsOutOfRange(t *testing.T) {
	var histogram Histogram
	histogram.Record(-5)
	histogram.Record(1 << 40)
	summary := histogram.Drain()
	if summary.Total() != 2 || summary.Max != 1<<32-1 {
		t.Fatalf("total %d max %d", summary.Total(), summary.Max)
	}
}
