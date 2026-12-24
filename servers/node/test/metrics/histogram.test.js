import assert from 'node:assert/strict';
import { test } from 'node:test';
import { BUCKET_COUNT, Histogram, bucketIndex } from '../../src/metrics/histogram.js';

// index = value for value < 32. Else index = 32 + (msb - 5) * 32 + ((value >> (msb - 5)) & 31).
const KNOWN_PAIRS = [
  [0, 0],
  [1, 1],
  [31, 31],
  [32, 32],
  [33, 33],
  [63, 63],
  [64, 64],
  [65, 64],
  [66, 65],
  [127, 95],
  [128, 96],
  [1000, 190],
  [1_000_000, 509],
  [2 ** 31, 864],
  [4_294_967_295, 895],
];

test('the histogram has 896 buckets', () => {
  assert.equal(BUCKET_COUNT, 896);
});

for (const [value, index] of KNOWN_PAIRS) {
  test(`value ${value} falls in bucket ${index}`, () => {
    assert.equal(bucketIndex(value), index);
  });
}

test('drain returns max and the non-empty buckets, then clears them', () => {
  const histogram = new Histogram();
  for (const value of [5, 5, 1000, 70]) histogram.record(value);
  assert.deepEqual(histogram.drain(), { max: 1000, b: [[5, 2], [67, 1], [190, 1]] });
  assert.equal(histogram.drain(), null);
});

test('record clamps negative, fractional and huge values', () => {
  const histogram = new Histogram();
  histogram.record(-3);
  histogram.record(2.9);
  histogram.record(2 ** 40);
  assert.deepEqual(histogram.drain(), { max: 4_294_967_295, b: [[0, 1], [2, 1], [895, 1]] });
});
