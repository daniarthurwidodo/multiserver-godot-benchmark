import { describe, expect, it } from "vitest";
import { makeRun } from "../logic/testFixtures";
import { validateRunsFile } from "./validate";

const makeFile = (runs: unknown[]) => ({ generated_at: "2026-01-01T00:00:00Z", sample: false, runs });

describe("validateRunsFile", () => {
  it("accepts a valid file", () => {
    expect(validateRunsFile(makeFile([makeRun()])).runs).toHaveLength(1);
  });
  it("names a bad top-level field", () => {
    expect(() => validateRunsFile({ ...makeFile([]), sample: "yes" })).toThrow(/sample must be true or false/);
  });
  it("names the path of a bad nested field", () => {
    const badRun = makeRun();
    const badStep = { ...badRun.steps[0], rtt_p99_us: "slow" };
    expect(() => validateRunsFile(makeFile([{ ...badRun, steps: [badStep] }]))).toThrow(
      /runs\[0\]\.steps\[0\]\.rtt_p99_us must be a finite number/,
    );
  });
  it("names a missing field and a bad enum", () => {
    const { commit: _commit, ...withoutCommit } = makeRun();
    expect(() => validateRunsFile(makeFile([withoutCommit]))).toThrow(/runs\[0\]\.commit must be a string/);
    expect(() => validateRunsFile(makeFile([makeRun({ scenario: "chess" as never })]))).toThrow(/runs\[0\]\.scenario/);
  });
  it("rejects input that is not an object", () => {
    expect(() => validateRunsFile(null)).toThrow(/the file must be an object/);
  });
});

describe("validateRunsFile builds", () => {
  const goodBuild = {
    lang: "go", built_at: "2026-01-01T00:00:00Z", commit: "abc", dirty: false, build_seconds: 50,
    image_bytes: 1000, engine: "docker", host: { os: "linux", arch: "amd64", cpu_count: 8 },
  };
  it("accepts a file with builds and a file without", () => {
    expect(validateRunsFile({ ...makeFile([]), builds: [goodBuild] }).builds).toHaveLength(1);
    expect(validateRunsFile(makeFile([])).builds).toBeUndefined();
  });
  it("names the field of a bad build", () => {
    const badFile = { ...makeFile([]), builds: [{ ...goodBuild, engine: "lxc" }] };
    expect(() => validateRunsFile(badFile)).toThrow(/builds\[0\]\.engine must be one of docker, podman/);
  });
});
