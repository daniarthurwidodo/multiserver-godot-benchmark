/** Monotonic milliseconds with microsecond detail. Use it to stamp the arrival of a packet. */
export function nowMs() {
  return performance.now();
}
