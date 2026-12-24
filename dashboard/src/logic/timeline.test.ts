import { describe, expect, it } from "vitest";
import type { TimelinePoint } from "../data/types";
import { makeRun } from "./testFixtures";
import { checkMemoryStability } from "./timeline";

const MINUTE_MS = 60_000;
const MIB = 1024 * 1024;

function serverPoint(minute: number, memoryMib: number): TimelinePoint {
  return {
    ts_ms: minute * MINUTE_MS, source: "server", step: 1, clients: 100, interval_ms: MINUTE_MS,
    packets_in: 0, packets_out: 0, errors: 0, cpu_usec: 0, mem_bytes: memoryMib * MIB, rtt_p99_us: 0,
  };
}

const minutes = Array.from({ length: 61 }, (_, minute) => minute);

describe("checkMemoryStability (AC13)", () => {
  it("passes when memory is flat", () => {
    const run = makeRun({ timeline: minutes.map((minute) => serverPoint(minute, 500)) });
    expect(checkMemoryStability(run)?.isStable).toBe(true);
  });
  it("fails when memory grows more than 10%", () => {
    const run = makeRun({ timeline: minutes.map((minute) => serverPoint(minute, 500 + minute * 5)) });
    expect(checkMemoryStability(run)?.isStable).toBe(false);
  });
  it("returns null for a short or empty timeline", () => {
    expect(checkMemoryStability(makeRun())).toBeNull();
    expect(checkMemoryStability(makeRun({ timeline: [serverPoint(0, 1), serverPoint(5, 1)] }))).toBeNull();
  });
});
