import { describe, expect, it } from "vitest";
import { makeRun, makeRunWithP99 } from "./testFixtures";
import { getExclusionReasons, selectComparedRuns } from "./runs";
import { median } from "./stats";
import { needsRerun, summarizeLanguages } from "./summary";

const P99_BASE_US = 100_000;
const P99_AT_THRESHOLD_US = 115_000;
const P99_JUST_ABOVE_US = 115_001;

describe("median", () => {
  it("returns the middle of 3 runs", () => {
    expect(median([900, 1100, 1000])).toBe(1000);
  });
  it("handles empty and even input", () => {
    expect(median([])).toBeNull();
    expect(median([1, 3])).toBe(2);
  });
});

describe("needsRerun", () => {
  it("does not flag exactly 15%", () => {
    expect(needsRerun([P99_BASE_US, P99_AT_THRESHOLD_US, P99_BASE_US])).toBe(false);
  });
  it("flags just above 15%", () => {
    expect(needsRerun([P99_BASE_US, P99_JUST_ABOVE_US])).toBe(true);
  });
  it("does not flag one run or zero values", () => {
    expect(needsRerun([P99_BASE_US])).toBe(false);
    expect(needsRerun([0, 0])).toBe(false);
  });
});

describe("exclusion of runs", () => {
  const goodRun = makeRun();
  const invalidRun = makeRun({ valid: false });
  const dirtyRun = makeRun({ dirty: true });
  const devRun = makeRun({ host: { os: "darwin", arch: "arm64", cpu_count: 10 } });

  it("names the reason for each excluded run", () => {
    expect(getExclusionReasons(goodRun)).toEqual([]);
    expect(getExclusionReasons(invalidRun)).toEqual(["invalid"]);
    expect(getExclusionReasons(dirtyRun)).toEqual(["dirty"]);
    expect(getExclusionReasons(devRun)).toEqual(["development"]);
  });
  it("keeps only comparable runs by default", () => {
    const runs = [goodRun, invalidRun, dirtyRun, devRun];
    expect(selectComparedRuns(runs, false)).toEqual([goodRun]);
    expect(selectComparedRuns(runs, true)).toHaveLength(runs.length);
  });
});

describe("summarizeLanguages", () => {
  it("sorts by median capacity and keeps ties stable", () => {
    const runs = [
      makeRun({ lang: "node", capacity_clients: 500 }),
      makeRun({ lang: "java", capacity_clients: 800 }),
      makeRun({ lang: "go", capacity_clients: 800 }),
    ];
    expect(summarizeLanguages(runs, false).map((row) => row.lang)).toEqual(["java", "go", "node"]);
  });
  it("shows a language with only excluded runs, without capacity", () => {
    const [row] = summarizeLanguages([makeRun({ valid: false })], false);
    expect(row.medianCapacity).toBeNull();
    expect(row.excludedRuns).toBe(1);
    expect(row.flags).toContain("invalid");
  });
  it("raises the rerun flag and the limit flag", () => {
    const runs = [
      makeRunWithP99(P99_BASE_US),
      makeRunWithP99(P99_JUST_ABOVE_US, { limit_found: false }),
    ];
    const [row] = summarizeLanguages(runs, false);
    expect(row.flags).toEqual(["rerun_needed", "limit_not_found"]);
    expect(row.p99AtCapacityUs).toBe((P99_BASE_US + P99_JUST_ABOVE_US) / 2);
  });
});
