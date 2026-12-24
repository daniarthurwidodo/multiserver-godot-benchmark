// Contract for public/data/runs.json. Names match the SQL columns of reports/benchmark.db.
// Changing a field here means changing the Go export too.

export const SCENARIOS = ["echo", "room", "fighting", "racing", "battle_royale"] as const;
export const TRANSPORTS = ["udp", "ws"] as const;
export const BUILD_ENGINES = ["docker", "podman"] as const;
export const MEM_SOURCES = ["cgroup", "process", ""] as const;
export const PROVIDER_KINDS = ["cloud", "self-hosted"] as const;
export const PRICE_STATUSES = ["third-party", "estimate", "unknown"] as const;
export const PROGRESS_STATES = ["running", "finished", "failed"] as const;
export const TIMELINE_SOURCES = ["loadgen", "server"] as const;

export type Scenario = (typeof SCENARIOS)[number];
export type Transport = (typeof TRANSPORTS)[number];
export type BuildEngine = (typeof BUILD_ENGINES)[number];
export type MemSource = (typeof MEM_SOURCES)[number];
export type ProviderKind = (typeof PROVIDER_KINDS)[number];
export type PriceStatus = (typeof PRICE_STATUSES)[number];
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
  // Optional: files from before AC15 lack them. A value of 0 means unknown.
  server_mem_per_client_bytes?: number;
  mem_source?: MemSource;
  // Optional: bytes that the server sends to and gets from one client each second. 0 = unknown.
  server_bytes_out_per_client_per_sec?: number;
  server_bytes_in_per_client_per_sec?: number;
  server_packets_out_per_client_per_sec?: number;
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
  // Optional, 0 = unknown.
  server_mem_idle_bytes?: number;
  // Optional: from MPBENCH_HOST ("" = unknown) and the CPU of the server host.
  host_label?: string;
  cpu_model?: string;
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
  // Optional, 0 = unknown.
  server_mem_bytes?: number;
  // Optional: the writer may leave them out until the run ends.
  capacity_clients?: number;
  message?: string;
  queue?: RunQueue | null;
}

// Contract for public/data/prices.json. The owner edits this file by hand.
// A price of null means "not set": never show it as 0.
// Price of outbound traffic (egress). Inbound traffic is free. GB in the file means GiB.
export interface EgressPrice {
  included_gib: number;
  usd_per_gib: number;
  status: PriceStatus;
  source_url: string;
  note: string;
}

export interface CloudProvider {
  id: string;
  name: string;
  instance: string;
  vcpu: number;
  ram_gib: number | null;
  hourly_usd: number | null;
  monthly_usd: number | null;
  status: PriceStatus;
  source_url: string;
  note: string;
  // Optional: a provider without it shows bandwidth as n/a.
  egress?: EgressPrice;
  // Optional. The runs of this hardware give the capacity of this provider.
  host_label?: string;
  // Optional: "self-hosted" uses the fields below instead of monthly_usd. Default is "cloud".
  kind?: ProviderKind;
  hardware_usd?: number | null;
  lifetime_months?: number | null;
  power_watts?: number | null;
  electricity_usd_per_kwh?: number | null;
  internet_monthly_usd?: number | null;
  upload_mbit?: number | null;
}

export interface BenchmarkPlan {
  machines: number;
  hours_low: number;
  hours_mid: number;
  hours_high: number;
  setup_hours: number;
  note: string;
}

export interface PricesFile {
  updated_at: string;
  currency: string;
  hours_per_month: number;
  providers: CloudProvider[];
  benchmark_plan: BenchmarkPlan;
}
