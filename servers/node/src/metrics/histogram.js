import { HISTOGRAM_SUB_BUCKETS } from '../protocol/constants.js';

const SUB_BUCKET_BITS = Math.log2(HISTOGRAM_SUB_BUCKETS);
const U32_BITS = 32;
const MAX_U32 = 0xffffffff;
export const BUCKET_COUNT = HISTOGRAM_SUB_BUCKETS + (U32_BITS - SUB_BUCKET_BITS) * HISTOGRAM_SUB_BUCKETS;

/** Bucket index of a value in microseconds. See SPEC section 4. */
export function bucketIndex(value) {
  if (value < HISTOGRAM_SUB_BUCKETS) return value;
  const shift = U32_BITS - 1 - Math.clz32(value) - SUB_BUCKET_BITS;
  return HISTOGRAM_SUB_BUCKETS + shift * HISTOGRAM_SUB_BUCKETS + ((value >>> shift) & (HISTOGRAM_SUB_BUCKETS - 1));
}

/** Log-linear histogram. `drain` returns the SPEC form and clears the counts. */
export class Histogram {
  #counts = new Float64Array(BUCKET_COUNT);
  #total = 0;
  #max = 0;

  record(valueUs) {
    let value = Math.floor(valueUs);
    if (!(value > 0)) value = 0;
    if (value > MAX_U32) value = MAX_U32;
    this.#counts[bucketIndex(value)] += 1;
    this.#total += 1;
    if (value > this.#max) this.#max = value;
  }

  /** @returns {{ max: number, b: number[][] } | null} null when nothing was recorded */
  drain() {
    if (this.#total === 0) return null;
    const buckets = [];
    for (let index = 0; index < BUCKET_COUNT; index += 1) {
      if (this.#counts[index] === 0) continue;
      buckets.push([index, this.#counts[index]]);
      this.#counts[index] = 0;
    }
    const summary = { max: this.#max, b: buckets };
    this.#total = 0;
    this.#max = 0;
    return summary;
  }
}
