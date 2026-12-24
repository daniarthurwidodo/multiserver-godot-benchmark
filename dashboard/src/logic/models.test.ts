import { describe, expect, it } from "vitest";
import { buildRunModel } from "./models";
import { makeRun } from "./testFixtures";

describe("buildRunModel showDevBanner", () => {
  it("is false for a Linux run", () => {
    expect(buildRunModel(makeRun()).showDevBanner).toBe(false);
  });
  it("is true for a run from another OS", () => {
    const darwinRun = makeRun({ host: { os: "darwin", arch: "arm64", cpu_count: 10 } });
    expect(buildRunModel(darwinRun).showDevBanner).toBe(true);
  });
});
