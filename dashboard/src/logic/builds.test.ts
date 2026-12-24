import { describe, expect, it } from "vitest";
import type { Build } from "../data/types";
import { buildLatestBuildRows, formatBuildTime, getBuildFlags } from "./builds";

function makeBuild(overrides: Partial<Build> = {}): Build {
  return {
    lang: "go",
    built_at: "2026-01-01T00:00:00Z",
    commit: "abc1234",
    dirty: false,
    build_seconds: 60,
    image_bytes: 20_971_520,
    engine: "docker",
    host: { os: "linux", arch: "amd64", cpu_count: 8 },
    ...overrides,
  };
}

describe("formatBuildTime", () => {
  it("formats m:ss", () => {
    expect(formatBuildTime(0)).toBe("0:00");
    expect(formatBuildTime(59.6)).toBe("1:00");
    expect(formatBuildTime(65)).toBe("1:05");
    expect(formatBuildTime(754)).toBe("12:34");
  });
});

describe("buildLatestBuildRows", () => {
  it("picks the newest build for each language, whatever the array order", () => {
    const older = makeBuild({ built_at: "2026-01-01T00:00:00Z", build_seconds: 10 });
    const newer = makeBuild({ built_at: "2026-02-01T00:00:00Z", build_seconds: 20 });
    const [row] = buildLatestBuildRows([older, newer], ["go"]);
    expect(row.latest?.build_seconds).toBe(20);
    expect(row.buildCount).toBe(2);
  });
  it("keeps a row without a build", () => {
    const rows = buildLatestBuildRows([makeBuild()], ["go", "rust"]);
    expect(rows[1]).toEqual({ lang: "rust", latest: null, buildCount: 0, flags: [] });
  });
  it("handles an empty list", () => {
    expect(buildLatestBuildRows([], [])).toEqual([]);
  });
});

describe("getBuildFlags", () => {
  it("raises dirty and development flags", () => {
    expect(getBuildFlags(makeBuild())).toEqual([]);
    expect(getBuildFlags(makeBuild({ dirty: true }))).toEqual(["dirty"]);
    const darwinHost = { os: "darwin", arch: "arm64", cpu_count: 10 };
    expect(getBuildFlags(makeBuild({ host: darwinHost }))).toEqual(["development"]);
  });
});
