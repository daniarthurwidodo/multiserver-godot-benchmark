"""The log-linear histogram of protocol/SPEC.md section 4. Values are microseconds."""

SUB_BUCKET_BITS = 5
SUB_BUCKETS = 1 << SUB_BUCKET_BITS
VALUE_BITS = 32
BUCKET_COUNT = SUB_BUCKETS + (VALUE_BITS - SUB_BUCKET_BITS) * SUB_BUCKETS
MAX_VALUE = (1 << VALUE_BITS) - 1


def bucket_index(value):
    if value < SUB_BUCKETS:
        return value
    shift = value.bit_length() - 1 - SUB_BUCKET_BITS
    return SUB_BUCKETS + shift * SUB_BUCKETS + ((value >> shift) & (SUB_BUCKETS - 1))


def bucket_lower_bound(index):
    if index < SUB_BUCKETS:
        return index
    shift, sub = divmod(index - SUB_BUCKETS, SUB_BUCKETS)
    return (SUB_BUCKETS + sub) << shift


class Histogram:
    def __init__(self):
        self._counts = [0] * BUCKET_COUNT
        self._max = 0

    def record(self, value_us):
        value = min(max(value_us, 0), MAX_VALUE)
        self._counts[bucket_index(value)] += 1
        if value > self._max:
            self._max = value

    def drain(self):
        """Return `{"max": ..., "b": [[index, count], ...]}` and clear the counts. Return None if empty."""
        buckets = [[index, count] for index, count in enumerate(self._counts) if count]
        summary = {"max": self._max, "b": buckets}
        self._counts = [0] * BUCKET_COUNT
        self._max = 0
        return summary if buckets else None
