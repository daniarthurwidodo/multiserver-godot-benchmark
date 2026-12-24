import type { Run, Step } from "../data/types";

export function makeStep(overrides: Partial<Step> = {}): Step {
  return {
    step: 1,
    clients: 1000,
    seconds: 120,
    rtt_p50_us: 2000,
    rtt_p95_us: 5000,
    rtt_p99_us: 10000,
    rtt_max_us: 20000,
    packets_out: 2_400_000,
    packets_in: 2_400_000,
    loss_rate: 0,
    errors: 0,
    disconnects: 0,
    loadgen_cpu_percent: 20,
    server_cpu_percent: 50,
    server_mem_peak_bytes: 104_857_600,
    server_gc_pause_max_us: 300,
    passed: true,
    fail_reasons: "",
    ...overrides,
  };
}

export function makeRun(overrides: Partial<Run> = {}): Run {
  return {
    run_name: "go-echo-udp-1",
    started_at: "2026-01-01T00:00:00Z",
    lang: "go",
    scenario: "echo",
    transport: "udp",
    vcpu: 1,
    commit: "abc1234",
    dirty: false,
    valid: true,
    limit_found: true,
    capacity_clients: 1000,
    host: { os: "linux", arch: "amd64", cpu_count: 8 },
    server_command: ["bin/go-server"],
    limits: { rtt_p99_us: 100000, error_rate: 0.001 },
    steps: [makeStep()],
    timeline: [],
    ...overrides,
  };
}

export function makeRunWithP99(p99Us: number, overrides: Partial<Run> = {}): Run {
  return makeRun({ steps: [makeStep({ rtt_p99_us: p99Us })], ...overrides });
}
