//! The log-linear histogram of SPEC.md section 4.

use std::sync::atomic::{AtomicU32, AtomicU64, Ordering};

const SUB_BUCKET_BITS: u32 = 5;
const SUB_BUCKETS: usize = 1 << SUB_BUCKET_BITS;
const SUB_BUCKET_MASK: u32 = (1 << SUB_BUCKET_BITS) - 1;
const VALUE_BITS: usize = 32;
pub const BUCKET_COUNT: usize = SUB_BUCKETS + (VALUE_BITS - SUB_BUCKET_BITS as usize) * SUB_BUCKETS;

/// The bucket index of a value in microseconds.
pub fn bucket_index(value: u32) -> usize {
    if (value as usize) < SUB_BUCKETS {
        return value as usize;
    }
    let highest_bit = VALUE_BITS as u32 - 1 - value.leading_zeros();
    let shift = highest_bit - SUB_BUCKET_BITS;
    SUB_BUCKETS + shift as usize * SUB_BUCKETS + ((value >> shift) & SUB_BUCKET_MASK) as usize
}

/// The lowest value of a bucket. A quantile uses it.
#[cfg(test)]
pub fn bucket_lower_bound(index: usize) -> u32 {
    if index < SUB_BUCKETS {
        return index as u32;
    }
    let shift = (index - SUB_BUCKETS) / SUB_BUCKETS;
    let sub_bucket = (index - SUB_BUCKETS) % SUB_BUCKETS;
    ((SUB_BUCKETS + sub_bucket) as u32) << shift
}

/// The values of one interval: the largest value and the buckets with a count above 0.
pub struct Summary {
    pub max: u32,
    pub buckets: Vec<(usize, u64)>,
}

impl Summary {
    /// The JSON form `{"max": <u32>, "b": [[<index>, <count>], ...]}`.
    pub fn to_json(&self) -> String {
        let pairs: Vec<String> = self.buckets.iter().map(|(index, count)| format!("[{index},{count}]")).collect();
        format!("{{\"max\":{},\"b\":[{}]}}", self.max, pairs.join(","))
    }
}

/// Records values without a lock. `drain` returns and clears the counts.
pub struct Histogram {
    counts: Box<[AtomicU64]>,
    max: AtomicU32,
}

impl Default for Histogram {
    fn default() -> Histogram {
        Histogram { counts: (0..BUCKET_COUNT).map(|_| AtomicU64::new(0)).collect(), max: AtomicU32::new(0) }
    }
}

impl Histogram {
    pub fn record(&self, value_us: i64) {
        let value = value_us.clamp(0, i64::from(u32::MAX)) as u32;
        self.counts[bucket_index(value)].fetch_add(1, Ordering::Relaxed);
        self.max.fetch_max(value, Ordering::Relaxed);
    }

    /// Returns None when nothing was recorded.
    pub fn drain(&self) -> Option<Summary> {
        let buckets: Vec<(usize, u64)> = self
            .counts
            .iter()
            .enumerate()
            .map(|(index, count)| (index, count.swap(0, Ordering::Relaxed)))
            .filter(|(_, count)| *count > 0)
            .collect();
        let max = self.max.swap(0, Ordering::Relaxed);
        if buckets.is_empty() {
            return None;
        }
        Some(Summary { max, buckets })
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    // Each pair follows SPEC.md section 4: msb = highest set bit, shift = msb - 5,
    // index = 32 + shift * 32 + ((v >> shift) & 31).
    const KNOWN_PAIRS: [(u32, usize); 14] = [
        (0, 0),
        (1, 1),
        (31, 31),
        (32, 32),
        (33, 33),
        (63, 63),
        (64, 64),
        (65, 64),
        (66, 65),
        (100, 82),
        (1_000, 190),
        (100_000, 32 + 11 * 32 + 16),
        (1_000_000, 32 + 14 * 32 + 29),
        (u32::MAX, BUCKET_COUNT - 1),
    ];

    #[test]
    fn known_values_map_to_known_buckets() {
        for (value, index) in KNOWN_PAIRS {
            assert_eq!(bucket_index(value), index, "value {value}");
        }
    }

    #[test]
    fn bucket_count_matches_the_spec() {
        assert_eq!(BUCKET_COUNT, 896);
    }

    #[test]
    fn lower_bound_is_within_three_percent() {
        let mut value = 1u32;
        while value < u32::MAX / 2 {
            let bound = bucket_lower_bound(bucket_index(value));
            assert!(bound <= value, "bound {bound} above value {value}");
            assert!(f64::from(value - bound) <= f64::from(value) * 0.032, "value {value} bound {bound}");
            value += value / 7 + 1;
        }
    }

    #[test]
    fn every_bucket_lower_bound_maps_back_to_its_index() {
        for index in 0..BUCKET_COUNT {
            assert_eq!(bucket_index(bucket_lower_bound(index)), index);
        }
    }

    #[test]
    fn drain_returns_only_used_buckets_and_clears() {
        let histogram = Histogram::default();
        assert!(histogram.drain().is_none());
        histogram.record(40);
        histogram.record(41);
        histogram.record(5);
        histogram.record(-3);
        let summary = histogram.drain().expect("recorded values");
        assert_eq!(summary.max, 41);
        assert_eq!(summary.buckets, vec![(0, 1), (5, 1), (40, 1), (41, 1)]);
        assert_eq!(summary.to_json(), "{\"max\":41,\"b\":[[0,1],[5,1],[40,1],[41,1]]}");
        assert!(histogram.drain().is_none());
    }
}
