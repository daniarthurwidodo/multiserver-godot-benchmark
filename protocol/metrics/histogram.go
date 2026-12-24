// Package metrics implements the one metrics format of protocol/SPEC.md section 4.
package metrics

import (
	"encoding/json"
	"math"
	"math/bits"
	"sync/atomic"
)

const (
	subBucketBits = 5
	subBuckets    = 1 << subBucketBits
	bucketCount   = subBuckets + (32-subBucketBits)*subBuckets
)

func bucketIndex(value uint32) int {
	if value < subBuckets {
		return int(value)
	}
	shift := bits.Len32(value) - 1 - subBucketBits
	return subBuckets + shift*subBuckets + int((value>>shift)&(subBuckets-1))
}

func bucketLowerBound(index int) uint32 {
	if index < subBuckets {
		return uint32(index)
	}
	shift := (index - subBuckets) / subBuckets
	sub := (index - subBuckets) % subBuckets
	return uint32(subBuckets+sub) << shift
}

// Histogram records values lock-free. Drain returns and clears the counts.
type Histogram struct {
	counts [bucketCount]atomic.Uint64
	max    atomic.Uint32
}

func (histogram *Histogram) Record(valueUs int64) {
	value := uint32(min(max(valueUs, 0), math.MaxUint32))
	histogram.counts[bucketIndex(value)].Add(1)
	for {
		current := histogram.max.Load()
		if value <= current || histogram.max.CompareAndSwap(current, value) {
			return
		}
	}
}

func (histogram *Histogram) Drain() Summary {
	var summary Summary
	for index := range histogram.counts {
		summary.Counts[index] = histogram.counts[index].Swap(0)
	}
	summary.Max = histogram.max.Swap(0)
	return summary
}

// Summary is a histogram value that you can merge and ask for quantiles.
type Summary struct {
	Max    uint32
	Counts [bucketCount]uint64
}

func (summary *Summary) Merge(other Summary) {
	summary.Max = max(summary.Max, other.Max)
	for index, count := range other.Counts {
		summary.Counts[index] += count
	}
}

func (summary *Summary) Total() uint64 {
	var total uint64
	for _, count := range summary.Counts {
		total += count
	}
	return total
}

// Quantile returns the lowest value of the bucket that holds quantile q (0 to 1).
// It does not clamp to Max: a Record that races with Drain can leave Max too small.
func (summary *Summary) Quantile(q float64) uint32 {
	total := summary.Total()
	if total == 0 {
		return 0
	}
	target := uint64(math.Ceil(q * float64(total)))
	var seen uint64
	for index, count := range summary.Counts {
		seen += count
		if count > 0 && seen >= target {
			return bucketLowerBound(index)
		}
	}
	return summary.Max
}

type summaryJSON struct {
	Max     uint32      `json:"max"`
	Buckets [][2]uint64 `json:"b"`
}

func (summary Summary) MarshalJSON() ([]byte, error) {
	encoded := summaryJSON{Max: summary.Max, Buckets: [][2]uint64{}}
	for index, count := range summary.Counts {
		if count > 0 {
			encoded.Buckets = append(encoded.Buckets, [2]uint64{uint64(index), count})
		}
	}
	return json.Marshal(encoded)
}

func (summary *Summary) UnmarshalJSON(data []byte) error {
	var decoded summaryJSON
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	*summary = Summary{Max: decoded.Max}
	for _, pair := range decoded.Buckets {
		if pair[0] >= bucketCount {
			return errBucketIndex
		}
		summary.Counts[pair[0]] = pair[1]
	}
	return nil
}
