import { describe, expect, it } from "vitest";
import type { RunProgress } from "../data/types";
import { validateRunProgress } from "../data/validate";
import {
  buildProgressModel,
  formatElapsed,
  formatLastP99,
  formatQueue,
  getPercentDone,
  getProgressStatus,
  getStepLabel,
  shouldRefreshRuns,
} from "./progress";

const NOW_MS = Date.parse("2026-12-24T12:00:00Z");
const STALE_MS = 15_000;
const TEN_MINUTES_MS = 600_000;
const isoAgo = (ms: number): string => new Date(NOW_MS - ms).toISOString();

function makeProgress(overrides: Partial<RunProgress> = {}): RunProgress {
  return {
    updated_at: isoAgo(0),
    state: "running",
    run_name: "go-echo-udp-4vcpu-r1",
    lang: "go",
    scenario: "echo",
    transport: "udp",
    vcpu: 4,
    started_at: isoAgo(60_000),
    step: 3,
    steps_planned: 25,
    clients: 300,
    max_clients: 1000,
    step_elapsed_seconds: 7.2,
    step_seconds: 10,
    elapsed_seconds: 75,
    last_p99_us: 12_345,
    errors: 2,
    queue: { index: 5, total: 42 },
    ...overrides,
  };
}

describe("getProgressStatus", () => {
  it("is none without progress", () => {
    expect(getProgressStatus(null, NOW_MS)).toBe("none");
  });
  it("is running up to 15 s and stale after", () => {
    expect(getProgressStatus(makeProgress({ updated_at: isoAgo(STALE_MS) }), NOW_MS)).toBe("running");
    expect(getProgressStatus(makeProgress({ updated_at: isoAgo(STALE_MS + 1) }), NOW_MS)).toBe("stale");
  });
  it("shows finished and failed for less than 10 minutes", () => {
    const finished = makeProgress({ state: "finished", updated_at: isoAgo(TEN_MINUTES_MS - 1) });
    expect(getProgressStatus(finished, NOW_MS)).toBe("finished");
    expect(getProgressStatus({ ...finished, updated_at: isoAgo(TEN_MINUTES_MS) }, NOW_MS)).toBe("none");
    expect(getProgressStatus(makeProgress({ state: "failed" }), NOW_MS)).toBe("failed");
  });
});

describe("getPercentDone", () => {
  it("uses clients over max clients, clamped", () => {
    expect(getPercentDone(makeProgress())).toBe(30);
    expect(getPercentDone(makeProgress({ clients: 5000 }))).toBe(100);
    expect(getPercentDone(makeProgress({ clients: -5 }))).toBe(0);
  });
  it("uses the step when max clients is 0", () => {
    expect(getPercentDone(makeProgress({ max_clients: 0, step: 5, steps_planned: 20 }))).toBe(25);
    expect(getPercentDone(makeProgress({ max_clients: 0, steps_planned: 0 }))).toBe(0);
  });
  it("is 100 when finished", () => {
    expect(getPercentDone(makeProgress({ state: "finished", clients: 10 }))).toBe(100);
  });
});

describe("formatting", () => {
  it("formats elapsed time", () => {
    expect([0, 59, 60, 3599, 3600, 3661, -3, Number.NaN].map(formatElapsed)).toEqual([
      "0:00", "0:59", "1:00", "59:59", "1:00:00", "1:01:01", "0:00", "0:00",
    ]);
  });
  it("builds the step label", () => {
    expect(getStepLabel(makeProgress())).toBe("Step 3 of up to 25, 300 clients, 7 s of 10 s");
    expect(getStepLabel(makeProgress({ step: 0 }))).toBe("Waiting for the first step");
  });
  it("shows p99 in ms and handles none", () => {
    expect(formatLastP99(12_345)).toBe("12.35 ms");
    expect(formatLastP99(0)).toBe("none yet");
  });
  it("shows the queue text only with a queue", () => {
    expect(formatQueue({ index: 5, total: 42 })).toBe("Run 5 of 42");
    expect(formatQueue(null)).toBeNull();
    expect(formatQueue(undefined)).toBeNull();
  });
});

describe("buildProgressModel", () => {
  it("returns null for status none", () => {
    expect(buildProgressModel(makeProgress(), "none", NOW_MS)).toBeNull();
  });
  it("builds titles for each status", () => {
    const stale = makeProgress({ updated_at: isoAgo(20_000) });
    expect(buildProgressModel(stale, "stale", NOW_MS)?.title).toBe("No update for 20 s: the run may have stopped");
    expect(buildProgressModel(makeProgress(), "running", NOW_MS)?.summary).toBe("Go · Echo · UDP · 4 vCPU");
    const finished = makeProgress({ state: "finished", capacity_clients: 9000 });
    expect(buildProgressModel(finished, "finished", NOW_MS)?.title).toBe("Run finished: capacity 9,000 clients");
    const failed = makeProgress({ state: "failed", message: "server exited" });
    expect(buildProgressModel(failed, "failed", NOW_MS)?.title).toBe("Run failed: server exited");
  });
});

describe("shouldRefreshRuns", () => {
  const running = { runName: "a", state: "running" } as const;
  it("refreshes for a new run or a finished run", () => {
    expect(shouldRefreshRuns(running, { runName: "b", state: "running" })).toBe(true);
    expect(shouldRefreshRuns(running, { runName: "a", state: "finished" })).toBe(true);
  });
  it("does not refresh for the same state, a failure or no earlier value", () => {
    expect(shouldRefreshRuns(running, running)).toBe(false);
    expect(shouldRefreshRuns(running, { runName: "a", state: "failed" })).toBe(false);
    expect(shouldRefreshRuns(null, running)).toBe(false);
    expect(shouldRefreshRuns(running, null)).toBe(false);
  });
});

describe("validateRunProgress", () => {
  it("accepts a file without the optional fields and with a null queue", () => {
    expect(validateRunProgress({ ...makeProgress(), queue: null }).run_name).toBe("go-echo-udp-4vcpu-r1");
    const { queue: _queue, ...withoutQueue } = makeProgress();
    expect(validateRunProgress(withoutQueue).step).toBe(3);
  });
  it("names the bad field", () => {
    expect(() => validateRunProgress({ ...makeProgress(), state: "paused" })).toThrow(/progress\.json: state must be one of/);
    expect(() => validateRunProgress({ ...makeProgress(), queue: { index: "x", total: 2 } })).toThrow(/queue\.index must be a finite number/);
  });
});

describe("progress memory", () => {
  it("shows RAM only when the value is known", () => {
    const withMemory = buildProgressModel(makeProgress({ server_mem_bytes: 129_236_992 }), "running", NOW_MS);
    expect(withMemory?.memoryText).toBe("123.3 MiB");
    expect(buildProgressModel(makeProgress({ server_mem_bytes: 0 }), "running", NOW_MS)?.memoryText).toBeNull();
    expect(buildProgressModel(makeProgress(), "running", NOW_MS)?.memoryText).toBeNull();
  });
});
