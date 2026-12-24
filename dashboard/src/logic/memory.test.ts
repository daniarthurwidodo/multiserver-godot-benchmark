import { describe, expect, it } from "vitest";
import { buildMemoryBars, getRunMemory, MEMORY_CHARTS, summarizeLanguageMemory } from "./memory";
import { makeRun, makeStep } from "./testFixtures";
import { formatKibOrNa, formatMibOrNa, isKnownBytes, withUnit } from "./units";

const MIB = 1024 * 1024;
const KIB = 1024;

function runWithMemory(overrides: { lang?: string; peakMib: number; perClientKib: number; valid?: boolean }) {
  const step = makeStep({
    server_mem_peak_bytes: overrides.peakMib * MIB,
    server_mem_per_client_bytes: overrides.perClientKib * KIB,
    mem_source: "cgroup",
  });
  return makeRun({ lang: overrides.lang ?? "go", valid: overrides.valid ?? true, steps: [step], server_mem_idle_bytes: 10 * MIB });
}

describe("unit helpers", () => {
  it("treats 0, missing and bad values as unknown", () => {
    expect([0, undefined, null, -1, Number.NaN].map(isKnownBytes)).toEqual([false, false, false, false, false]);
    expect(isKnownBytes(1)).toBe(true);
  });
  it("shows n/a, never 0, for unknown memory", () => {
    expect(formatMibOrNa(0)).toBe("n/a");
    expect(formatKibOrNa(undefined)).toBe("n/a");
    expect(formatMibOrNa(3 * MIB)).toBe("3.0");
    expect(formatKibOrNa(1536)).toBe("1.5");
    expect(withUnit("n/a", "MiB")).toBe("n/a");
    expect(withUnit("3.0", "MiB")).toBe("3.0 MiB");
  });
});

describe("getRunMemory", () => {
  it("reads the capacity step, not another step", () => {
    const run = makeRun({
      capacity_clients: 1000,
      steps: [
        makeStep({ clients: 1000, server_mem_peak_bytes: 50 * MIB, server_mem_per_client_bytes: 2 * KIB }),
        makeStep({ step: 2, clients: 2000, passed: false, server_mem_peak_bytes: 90 * MIB }),
      ],
    });
    const memory = getRunMemory(run);
    expect(memory.peakBytes).toBe(50 * MIB);
    expect(memory.perClientBytes).toBe(2 * KIB);
    expect(memory.capacityClients).toBe(1000);
    expect(memory.idleBytes).toBeNull();
  });
  it("returns unknown for an old file without the new fields and for 0 values", () => {
    expect(getRunMemory(makeRun()).perClientBytes).toBeNull();
    expect(getRunMemory(makeRun({ steps: [makeStep({ server_mem_peak_bytes: 0 })] })).peakBytes).toBeNull();
  });
  it("returns unknown when no step is at capacity, and flags process memory", () => {
    expect(getRunMemory(makeRun({ capacity_clients: 0 })).peakBytes).toBeNull();
    const processRun = makeRun({ steps: [makeStep({ mem_source: "process" })] });
    expect(getRunMemory(processRun).isProcessSource).toBe(true);
  });
});

describe("summarizeLanguageMemory", () => {
  it("takes the median of the known values", () => {
    const runs = [10, 30, 20].map((peakMib) => runWithMemory({ peakMib, perClientKib: 4 }));
    const [summary] = summarizeLanguageMemory(runs, false);
    expect(summary.peakBytes).toBe(20 * MIB);
  });
  it("gives null, not 0, when every value is unknown or every run is excluded", () => {
    const [unknown] = summarizeLanguageMemory([makeRun()], false);
    expect(unknown.perClientBytes).toBeNull();
    const [excluded] = summarizeLanguageMemory([runWithMemory({ peakMib: 10, perClientKib: 1, valid: false })], false);
    expect(excluded.peakBytes).toBeNull();
    expect(summarizeLanguageMemory([runWithMemory({ peakMib: 10, perClientKib: 1, valid: false })], true)[0].peakBytes).toBe(10 * MIB);
  });
});

describe("buildMemoryBars", () => {
  it("converts to the chart unit and keeps null for unknown", () => {
    const memory = [
      { lang: "go", peakBytes: 20 * MIB, perClientBytes: 4 * KIB },
      { lang: "java", peakBytes: null, perClientBytes: null },
    ];
    const perClient = MEMORY_CHARTS.find((chart) => chart.key === "perClient");
    const peak = MEMORY_CHARTS.find((chart) => chart.key === "peak");
    expect(buildMemoryBars(memory, perClient!)).toEqual([{ lang: "go", value: 4 }, { lang: "java", value: null }]);
    expect(buildMemoryBars(memory, peak!)[0].value).toBe(20);
  });
});
