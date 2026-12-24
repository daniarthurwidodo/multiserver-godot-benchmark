import { describe, expect, it } from "vitest";
import { makeStep } from "./testFixtures";
import { formatStepResult, repliesPerSecond } from "./steps";
import { formatFractionAsPercent, formatMib, formatMs } from "./units";

describe("units", () => {
  it("shows RTT in ms with 2 decimals", () => {
    expect(formatMs(12_345)).toBe("12.35");
    expect(formatMs(0)).toBe("0.00");
  });
  it("shows memory in MiB", () => {
    expect(formatMib(1_572_864)).toBe("1.5");
  });
  it("shows a loss fraction as percent", () => {
    expect(formatFractionAsPercent(0.0125)).toBe("1.25");
  });
});

describe("step helpers", () => {
  it("derives replies per second from packets_in and seconds", () => {
    expect(repliesPerSecond(makeStep({ packets_in: 1200, seconds: 120 }))).toBe(10);
    expect(repliesPerSecond(makeStep({ seconds: 0 }))).toBe(0);
  });
  it("shows pass or FAIL with reasons", () => {
    expect(formatStepResult(makeStep())).toBe("pass");
    expect(formatStepResult(makeStep({ passed: false, fail_reasons: "p99 too high" }))).toBe("FAIL: p99 too high");
  });
});
