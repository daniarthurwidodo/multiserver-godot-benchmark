import { BUILD_ENGINES, MEM_SOURCES, PRICE_STATUSES, PROVIDER_KINDS, PROGRESS_STATES, SCENARIOS, TIMELINE_SOURCES, TRANSPORTS, type PricesFile, type RunProgress, type RunsFile } from "./types";

export class DataValidationError extends Error {}

type Check = (value: unknown, path: string) => void;

const RUNS_FILE_NAME = "runs.json";
const PROGRESS_FILE_NAME = "progress.json";
const PRICES_FILE_NAME = "prices.json";

function describe(value: unknown): string {
  if (value === undefined) return "a missing value";
  if (value === null) return "null";
  if (Array.isArray(value)) return "an array";
  return `${typeof value} ${JSON.stringify(value)}`;
}

function reject(path: string, expected: string, value: unknown): never {
  const location = path === "" ? "the file" : path;
  throw new DataValidationError(`${location} must be ${expected}, got ${describe(value)}`);
}

const childPath = (path: string, key: string): string => (path === "" ? key : `${path}.${key}`);

const isRecord = (value: unknown): value is Record<string, unknown> =>
  typeof value === "object" && value !== null && !Array.isArray(value);

const text: Check = (value, path) => {
  if (typeof value !== "string") reject(path, "a string", value);
};

const finiteNumber: Check = (value, path) => {
  if (typeof value !== "number" || !Number.isFinite(value)) reject(path, "a finite number", value);
};

const flag: Check = (value, path) => {
  if (typeof value !== "boolean") reject(path, "true or false", value);
};

const isoDate: Check = (value, path) => {
  if (typeof value !== "string" || Number.isNaN(Date.parse(value))) reject(path, "an ISO date string", value);
};

const oneOf =
  (allowed: readonly string[]): Check =>
  (value, path) => {
    if (typeof value !== "string" || !allowed.includes(value)) reject(path, `one of ${allowed.join(", ")}`, value);
  };

const arrayOf =
  (checkItem: Check): Check =>
  (value, path) => {
    if (!Array.isArray(value)) reject(path, "an array", value);
    (value as unknown[]).forEach((item, index) => checkItem(item, `${path}[${index}]`));
  };

const objectOf =
  (shape: Record<string, Check>): Check =>
  (value, path) => {
    if (!isRecord(value)) reject(path, "an object", value);
    for (const [key, checkField] of Object.entries(shape)) {
      checkField((value as Record<string, unknown>)[key], childPath(path, key));
    }
  };

const optional =
  (check: Check): Check =>
  (value, path) => {
    if (value !== undefined) check(value, path);
  };

const nullable =
  (check: Check): Check =>
  (value, path) => {
    if (value !== null) check(value, path);
  };

const hostCheck = objectOf({ os: text, arch: text, cpu_count: finiteNumber });
const limitsCheck = objectOf({ rtt_p99_us: finiteNumber, error_rate: finiteNumber });

const stepCheck = objectOf({
  step: finiteNumber,
  clients: finiteNumber,
  seconds: finiteNumber,
  rtt_p50_us: finiteNumber,
  rtt_p95_us: finiteNumber,
  rtt_p99_us: finiteNumber,
  rtt_max_us: finiteNumber,
  packets_out: finiteNumber,
  packets_in: finiteNumber,
  loss_rate: finiteNumber,
  errors: finiteNumber,
  disconnects: finiteNumber,
  loadgen_cpu_percent: finiteNumber,
  server_cpu_percent: finiteNumber,
  server_mem_peak_bytes: finiteNumber,
  server_mem_per_client_bytes: optional(finiteNumber),
  server_bytes_out_per_client_per_sec: optional(finiteNumber),
  server_bytes_in_per_client_per_sec: optional(finiteNumber),
  server_packets_out_per_client_per_sec: optional(finiteNumber),
  mem_source: optional(oneOf(MEM_SOURCES)),
  server_gc_pause_max_us: finiteNumber,
  passed: flag,
  fail_reasons: text,
});

const timelinePointCheck = objectOf({
  ts_ms: finiteNumber,
  source: oneOf(TIMELINE_SOURCES),
  step: finiteNumber,
  clients: finiteNumber,
  interval_ms: finiteNumber,
  packets_in: finiteNumber,
  packets_out: finiteNumber,
  errors: finiteNumber,
  cpu_usec: finiteNumber,
  mem_bytes: finiteNumber,
  rtt_p99_us: finiteNumber,
});

const runCheck = objectOf({
  run_name: text,
  started_at: isoDate,
  lang: text,
  scenario: oneOf(SCENARIOS),
  transport: oneOf(TRANSPORTS),
  vcpu: finiteNumber,
  commit: text,
  dirty: flag,
  valid: flag,
  limit_found: flag,
  capacity_clients: finiteNumber,
  host: hostCheck,
  server_command: arrayOf(text),
  server_mem_idle_bytes: optional(finiteNumber),
  host_label: optional(text),
  cpu_model: optional(text),
  limits: limitsCheck,
  steps: arrayOf(stepCheck),
  timeline: arrayOf(timelinePointCheck),
});

const buildCheck = objectOf({
  lang: text,
  built_at: isoDate,
  commit: text,
  dirty: flag,
  build_seconds: finiteNumber,
  image_bytes: finiteNumber,
  engine: oneOf(BUILD_ENGINES),
  host: hostCheck,
});

const runsFileCheck = objectOf({
  generated_at: isoDate,
  sample: flag,
  runs: arrayOf(runCheck),
  builds: optional(arrayOf(buildCheck)),
});

function validateFile(check: Check, fileName: string, input: unknown): void {
  try {
    check(input, "");
  } catch (error) {
    if (!(error instanceof DataValidationError)) throw error;
    throw new DataValidationError(`Invalid ${fileName}: ${error.message}`);
  }
}

export function validateRunsFile(input: unknown): RunsFile {
  validateFile(runsFileCheck, RUNS_FILE_NAME, input);
  // The checks above prove the shape of every field.
  return input as RunsFile;
}

const progressCheck = objectOf({
  updated_at: isoDate,
  state: oneOf(PROGRESS_STATES),
  run_name: text,
  lang: text,
  scenario: text,
  transport: text,
  vcpu: finiteNumber,
  started_at: isoDate,
  step: finiteNumber,
  steps_planned: finiteNumber,
  clients: finiteNumber,
  max_clients: finiteNumber,
  step_elapsed_seconds: finiteNumber,
  step_seconds: finiteNumber,
  elapsed_seconds: finiteNumber,
  last_p99_us: finiteNumber,
  errors: finiteNumber,
  server_mem_bytes: optional(finiteNumber),
  capacity_clients: optional(finiteNumber),
  message: optional(text),
  queue: optional(nullable(objectOf({ index: finiteNumber, total: finiteNumber }))),
});

export function validateRunProgress(input: unknown): RunProgress {
  validateFile(progressCheck, PROGRESS_FILE_NAME, input);
  return input as RunProgress;
}

const providerCheck = objectOf({
  id: text,
  name: text,
  instance: text,
  vcpu: finiteNumber,
  ram_gib: nullable(finiteNumber),
  hourly_usd: nullable(finiteNumber),
  monthly_usd: nullable(finiteNumber),
  status: oneOf(PRICE_STATUSES),
  source_url: text,
  note: text,
  host_label: optional(text),
  kind: optional(oneOf(PROVIDER_KINDS)),
  hardware_usd: optional(nullable(finiteNumber)),
  lifetime_months: optional(nullable(finiteNumber)),
  power_watts: optional(nullable(finiteNumber)),
  electricity_usd_per_kwh: optional(nullable(finiteNumber)),
  internet_monthly_usd: optional(nullable(finiteNumber)),
  upload_mbit: optional(nullable(finiteNumber)),
  egress: optional(
    objectOf({
      included_gib: finiteNumber,
      usd_per_gib: finiteNumber,
      status: oneOf(PRICE_STATUSES),
      source_url: text,
      note: text,
    }),
  ),
});

const pricesCheck = objectOf({
  updated_at: isoDate,
  currency: text,
  hours_per_month: finiteNumber,
  providers: arrayOf(providerCheck),
  benchmark_plan: objectOf({
    machines: finiteNumber,
    hours_low: finiteNumber,
    hours_mid: finiteNumber,
    hours_high: finiteNumber,
    setup_hours: finiteNumber,
    note: text,
  }),
});

export function validatePricesFile(input: unknown): PricesFile {
  validateFile(pricesCheck, PRICES_FILE_NAME, input);
  return input as PricesFile;
}
