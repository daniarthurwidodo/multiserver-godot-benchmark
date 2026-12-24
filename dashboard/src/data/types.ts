// Contract for public/data/runs.json. Names match the SQL columns of reports/benchmark.db.
// Changing a field here means changing the Go export too.

export const SCENARIOS = ["echo", "room", "fighting", "racing", "battle_royale"] as const;
export const TRANSPORTS = ["udp", "ws"] as const;
export const BUILD_ENGINES = ["docker", "podman"] as const;
export const PROGRESS_STATES = ["running", "finished", "failed"] as const;
export const TIMELINE_SOURCES = ["loadgen", "server"] as const;

export type Scenario = (typeof SCENARIOS)[number];
export type Transport = (typeof TRANSPORTS)[number];
export type BuildEngine = (typeof BUILD_ENGINES)[number];
export type ProgressState = (typeof PROGRESS_STATES)[number];
export type TimelineSource = (typeof TIMELINE_SOURCES)[number];

export interface Host {
  os: string;
  arch: string;
  cpu_count: number;
}

export interface Limits {
  rtt_p99_us: number;
  error_rate: number;
}

export interface Step {
  step: number;
  clients: number;
  seconds: number;
  rtt_p50_us: number;
  rtt_p95_us: number;
  rtt_p99_us: number;
  rtt_max_us: number;
  packets_out: number;
  packets_in: number;
  loss_rate: number;
  errors: number;
  disconnects: number;
  loadgen_cpu_percent: number;
  server_cpu_percent: number;
  server_mem_peak_bytes: number;
  server_gc_pause_max_us: number;
  passed: boolean;
  fail_reasons: string;
}

export interface TimelinePoint {
  ts_ms: number;
  source: TimelineSource;
  step: number;
  clients: number;
  interval_ms: number;
  packets_in: number;
  packets_out: number;
  errors: number;
  cpu_usec: number;
  mem_bytes: number;
  rtt_p99_us: number;
}

export interface Run {
  run_name: string;
  started_at: string;
  lang: string;
  scenario: Scenario;
  transport: Transport;
  vcpu: number;
  commit: string;
  dirty: boolean;
  valid: boolean;
  limit_found: boolean;
  capacity_clients: number;
  host: Host;
  server_command: string[];
  limits: Limits;
  steps: Step[];
  timeline: TimelinePoint[];
}

export interface Build {
  lang: string;
  built_at: string;
  commit: string;
  dirty: boolean;
  build_seconds: number;
  image_bytes: number;
  engine: BuildEngine;
  host: Host;
}

export interface RunsFile {
  generated_at: string;
  sample: boolean;
  runs: Run[];
  // Optional: files written before AC23 have no builds. Newest first within each language.
  builds?: Build[];
}

export interface RunQueue {
  index: number;
  total: number;
}

// Contract for public/data/progress.json, written by `bench run` each second.
// scenario and transport stay plain strings: the file must show any run, also an unknown one.
export interface RunProgress {
  updated_at: string;
  state: ProgressState;
  run_name: string;
  lang: string;
  scenario: string;
  transport: string;
  vcpu: number;
  started_at: string;
  step: number;
  steps_planned: number;
  clients: number;
  max_clients: number;
  step_elapsed_seconds: number;
  step_seconds: number;
  elapsed_seconds: number;
  last_p99_us: number;
  errors: number;
  // Optional: the writer may leave them out until the run ends.
  capacity_clients?: number;
  message?: string;
  queue?: RunQueue | null;
}
