// Writes public/data/runs.json with fake data for UI development. Deterministic.
import { mkdirSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const SEED = 20260101;
const GENERATED_AT = "2026-12-24T00:00:00Z";
const FIRST_RUN_START_MS = Date.parse("2026-12-01T08:00:00Z");
const HOURS_BETWEEN_RUNS_MS = 3_600_000;
const STEP_SECONDS = 120;
const STEP_COUNT_TARGET = 6;
const RUNS_PER_COMBINATION = 3;
const TIMELINE_INTERVAL_MS = 30_000;
const TICKS_PER_SECOND = 20;
const MIB = 1024 * 1024;
const RTT_LIMIT_US = 100_000;
const ERROR_RATE_LIMIT = 0.001;
const KNEE_EXPONENT = 6;
const P99_NOISE = 0.03;
const RERUN_P99_FACTORS = [0.8, 1.0, 1.35];
const MAX_BUILDS_PER_LANGUAGE = 3;
const FIRST_BUILD_AT_MS = Date.parse("2026-11-30T10:00:00Z");
const MS_BETWEEN_BUILDS = 3 * 24 * 3_600_000;
const SCENARIOS = ["echo", "room"];
const TRANSPORTS = ["udp", "ws"];
const VCPUS = [1, 4];

// Echo, UDP, 1 vCPU capacity and memory model for each language.
const LANGUAGES = {
  java: { capacity: 9000, scale4: 3.2, baseMs: 2.5, idleMib: 180, kibPerClient: 6, gcUs: 6000, command: ["java", "-jar", "server.jar"] },
  node: { capacity: 4500, scale4: 1.2, baseMs: 3.0, idleMib: 60, kibPerClient: 4, gcUs: 3000, command: ["node", "server.js"] },
  go: { capacity: 12000, scale4: 3.5, baseMs: 1.2, idleMib: 20, kibPerClient: 3, gcUs: 500, command: ["bin/go-server"] },
  rust: { capacity: 16000, scale4: 3.7, baseMs: 0.8, idleMib: 8, kibPerClient: 1.5, gcUs: 0, command: ["bin/rust-server"] },
  csharp: { capacity: 8500, scale4: 3.0, baseMs: 2.0, idleMib: 90, kibPerClient: 4, gcUs: 8000, command: ["dotnet", "Server.dll"] },
  lua: { capacity: 3500, scale4: 1.0, baseMs: 3.5, idleMib: 12, kibPerClient: 2, gcUs: 0, command: ["luajit", "server.lua"] },
  python: { capacity: 1200, scale4: 1.1, baseMs: 5.0, idleMib: 35, kibPerClient: 8, gcUs: 12000, command: ["python", "-m", "server"] },
};
// Build time in seconds and image size in MiB, as [min, max].
const BUILD_RANGES = {
  go: { seconds: [40, 90], mib: [15, 25] },
  rust: { seconds: [150, 400], mib: [20, 40] },
  java: { seconds: [60, 150], mib: [200, 300] },
  csharp: { seconds: [60, 140], mib: [100, 220] },
  node: { seconds: [15, 40], mib: [150, 200] },
  lua: { seconds: [90, 300], mib: [80, 150] },
  python: { seconds: [20, 60], mib: [130, 180] },
};
// Memory is unknown for this combination, to show "n/a" in the dashboard.
const isMemoryUnknown = ({ lang, scenario }) => lang === "csharp" && scenario === "room";
const memorySourceOf = (lang) => (lang === "lua" ? "process" : "cgroup");
// Two hardware labels. The home server (old Xeon) has about half the capacity of the cloud host.
const CLOUD_HARDWARE = { hostLabel: "aws-c7i", cpuModel: "Intel Xeon Platinum 8488C", capacityFactor: 1, cpuCount: 16, nameSuffix: "" };
const HOME_HARDWARE = { hostLabel: "home-e5-2673v4", cpuModel: "Intel Xeon E5-2673 v4", capacityFactor: 0.55, cpuCount: 40, nameSuffix: "-home" };
const HOME_LANGUAGES = ["go", "java", "rust"];
const LINUX_HOST = { os: "linux", arch: "amd64", cpu_count: 16 };
const DARWIN_HOST = { os: "darwin", arch: "arm64", cpu_count: 10 };
const SCENARIO_FACTOR = { echo: 1, room: 0.6 };
const TRANSPORT_FACTOR = { udp: 1, ws: 0.7 };
// Bytes that the server sends to one client each second (UDP echo, and a 50-player room).
const BYTES_OUT_PER_CLIENT = { echo: 1260, room: 60_000 };
const PACKETS_OUT_PER_CLIENT = 20;
const BYTES_IN_PER_CLIENT = 1000;
const SCENARIO_FANOUT = { echo: 1, room: 3 };

function makeRandom(seed) {
  let state = seed;
  return () => {
    state = (state + 0x6d2b79f5) | 0;
    let mixed = Math.imul(state ^ (state >>> 15), 1 | state);
    mixed = (mixed + Math.imul(mixed ^ (mixed >>> 7), 61 | mixed)) ^ mixed;
    return ((mixed ^ (mixed >>> 14)) >>> 0) / 4294967296;
  };
}

const random = makeRandom(SEED);
const jitter = (amount) => 1 + (random() * 2 - 1) * amount;
const round = (value, digits = 0) => Number(value.toFixed(digits));

function niceUnit(value) {
  const magnitude = 10 ** Math.floor(Math.log10(value));
  return Math.max(10, Math.round(value / magnitude / 0.5) * 0.5 * magnitude);
}

function buildMemoryFields(context, clients) {
  if (isMemoryUnknown(context)) return { server_mem_peak_bytes: 0, server_mem_per_client_bytes: 0, mem_source: "" };
  const { spec, idleBytes } = context;
  const peakBytes = Math.round(idleBytes + spec.kibPerClient * 1024 * clients * jitter(0.02));
  return {
    server_mem_peak_bytes: peakBytes,
    server_mem_per_client_bytes: Math.round((peakBytes - idleBytes) / clients),
    mem_source: memorySourceOf(context.lang),
  };
}

function buildStep(context, stepNumber, clients) {
  const { spec, trueCapacity, vcpu, scenario, p99Factor } = context;
  const load = clients / trueCapacity;
  const p50Us = spec.baseMs * 1000 * (1 + 0.5 * load ** 2) * jitter(0.03);
  const p99Us = (spec.baseMs * 1000 * 4 * (1 + load) + RTT_LIMIT_US * 0.99 * load ** KNEE_EXPONENT) * p99Factor * jitter(P99_NOISE);
  const lossRate = context.transport === "udp" ? 0.0005 * load + (load > 1 ? 0.01 * (load - 1) : 0) : 0;
  const errors = load > 1 ? Math.round(clients * 0.01 * (load - 1)) : 0;
  const packetsOut = clients * TICKS_PER_SECOND * STEP_SECONDS;
  const packetsIn = Math.round(packetsOut * SCENARIO_FANOUT[scenario] * (1 - lossRate));
  const cpuPercent = Math.min(vcpu * 100, load * vcpu * 92 * jitter(0.02) + 3);
  const passed = p99Us < RTT_LIMIT_US && errors / Math.max(clients, 1) < ERROR_RATE_LIMIT;
  return {
    step: stepNumber, clients, seconds: STEP_SECONDS,
    rtt_p50_us: Math.round(p50Us), rtt_p95_us: Math.round((p50Us + p99Us) / 2), rtt_p99_us: Math.round(p99Us), rtt_max_us: Math.round(p99Us * 1.8),
    packets_out: packetsOut, packets_in: packetsIn, loss_rate: round(lossRate, 5), errors,
    disconnects: Math.round(errors / 4),
    loadgen_cpu_percent: round(Math.min(60, 4 + 25 * load * jitter(0.05)), 1),
    server_cpu_percent: round(cpuPercent, 1),
    ...buildMemoryFields(context, clients),
    server_gc_pause_max_us: Math.round(spec.gcUs * (0.3 + load ** 3) * jitter(0.1)),
    server_bytes_out_per_client_per_sec: Math.round(BYTES_OUT_PER_CLIENT[scenario] * jitter(0.03)),
    server_bytes_in_per_client_per_sec: Math.round(BYTES_IN_PER_CLIENT * jitter(0.03)),
    server_packets_out_per_client_per_sec: PACKETS_OUT_PER_CLIENT,
    passed,
    fail_reasons: passed ? "" : `p99 RTT ${(p99Us / 1000).toFixed(2)} ms above ${(RTT_LIMIT_US / 1000).toFixed(2)} ms`,
  };
}

function buildSteps(context, options) {
  const steps = [];
  for (let stepNumber = 1; stepNumber <= options.maxSteps; stepNumber += 1) {
    const step = buildStep(context, stepNumber, stepNumber * context.unit);
    steps.push(step);
    if (!step.passed) break;
  }
  return steps;
}

function buildTimeline(run, startMs) {
  const rows = [];
  let elapsedMs = 0;
  for (const step of run.steps) {
    for (let at = TIMELINE_INTERVAL_MS; at <= step.seconds * 1000; at += TIMELINE_INTERVAL_MS) {
      const tsMs = startMs + elapsedMs + at;
      const common = { ts_ms: tsMs, step: step.step, clients: step.clients, interval_ms: TIMELINE_INTERVAL_MS };
      const intervalSeconds = TIMELINE_INTERVAL_MS / 1000;
      rows.push({ ...common, source: "loadgen", packets_in: Math.round(step.packets_in / step.seconds * intervalSeconds), packets_out: Math.round(step.packets_out / step.seconds * intervalSeconds), errors: Math.round(step.errors / 4), cpu_usec: 0, mem_bytes: 0, rtt_p99_us: Math.round(step.rtt_p99_us * jitter(0.05)) });
      rows.push({ ...common, source: "server", packets_in: 0, packets_out: 0, errors: 0, cpu_usec: Math.round((step.server_cpu_percent / 100) * TIMELINE_INTERVAL_MS * 1000), mem_bytes: Math.round(step.server_mem_peak_bytes * jitter(0.01)), rtt_p99_us: 0 });
    }
    elapsedMs += step.seconds * 1000;
  }
  return rows;
}

function buildCombination(lang, scenario, transport, vcpu, hardware = CLOUD_HARDWARE) {
  const spec = LANGUAGES[lang];
  const baseCapacity =
    spec.capacity * (vcpu === 4 ? spec.scale4 : 1) * SCENARIO_FACTOR[scenario] * TRANSPORT_FACTOR[transport] * hardware.capacityFactor;
  return { lang, scenario, transport, vcpu, spec, hardware, baseCapacity, unit: niceUnit(baseCapacity / STEP_COUNT_TARGET) };
}

// One entry per special case of the sample data.
function specialCase(combination, runIndex) {
  const key = `${combination.lang}/${combination.scenario}/${combination.transport}/${combination.vcpu}/${runIndex}`;
  return {
    isInvalid: key === "java/room/ws/1/3",
    isDirty: key === "go/echo/udp/4/2",
    isDarwin: key === "node/echo/ws/1/1",
    isLimitNotFound: key === "rust/echo/udp/4/2",
    p99Factor: combination.lang === "python" && combination.scenario === "echo" && combination.transport === "udp" && combination.vcpu === 1 ? RERUN_P99_FACTORS[runIndex - 1] : 1,
  };
}

function buildRun(combination, runIndex, runCounter) {
  const special = specialCase(combination, runIndex);
  const idleBytes = Math.round(combination.spec.idleMib * MIB * jitter(0.02));
  const context = { ...combination, trueCapacity: combination.baseCapacity, p99Factor: special.p99Factor, idleBytes };
  const maxSteps = special.isLimitNotFound ? STEP_COUNT_TARGET - 1 : STEP_COUNT_TARGET * 2;
  const steps = buildSteps(context, { maxSteps });
  const passedSteps = steps.filter((step) => step.passed);
  const startMs = FIRST_RUN_START_MS + runCounter * HOURS_BETWEEN_RUNS_MS;
  const run = {
    run_name: `${combination.lang}-${combination.scenario}-${combination.transport}-${combination.vcpu}vcpu${combination.hardware.nameSuffix}-r${runIndex}`,
    started_at: new Date(startMs).toISOString(),
    lang: combination.lang, scenario: combination.scenario, transport: combination.transport, vcpu: combination.vcpu,
    commit: special.isDirty ? "3f9a1c2" : "8d41e07", dirty: special.isDirty, valid: !special.isInvalid,
    limit_found: !special.isLimitNotFound && steps.some((step) => !step.passed),
    capacity_clients: passedSteps.length > 0 ? passedSteps[passedSteps.length - 1].clients : 0,
    host: special.isDarwin ? { os: "darwin", arch: "arm64", cpu_count: 10 } : { os: "linux", arch: "amd64", cpu_count: combination.hardware.cpuCount },
    server_command: combination.spec.command,
    host_label: combination.hardware.hostLabel,
    cpu_model: combination.hardware.cpuModel,
    server_mem_idle_bytes: isMemoryUnknown(combination) ? 0 : idleBytes,
    limits: { rtt_p99_us: RTT_LIMIT_US, error_rate: ERROR_RATE_LIMIT },
    steps, timeline: [],
  };
  if (runIndex === 1) run.timeline = buildTimeline(run, startMs);
  return run;
}

function buildAllRuns() {
  const runs = [];
  for (const scenario of SCENARIOS) {
    for (const transport of TRANSPORTS) {
      for (const vcpu of VCPUS) {
        for (const lang of Object.keys(LANGUAGES)) {
          const combination = buildCombination(lang, scenario, transport, vcpu);
          for (let runIndex = 1; runIndex <= RUNS_PER_COMBINATION; runIndex += 1) {
            runs.push(buildRun(combination, runIndex, runs.length));
          }
        }
      }
    }
  }
  for (const lang of HOME_LANGUAGES) {
    const combination = buildCombination(lang, "echo", "udp", 4, HOME_HARDWARE);
    for (let runIndex = 1; runIndex <= RUNS_PER_COMBINATION; runIndex += 1) runs.push(buildRun(combination, runIndex, runs.length));
  }
  return runs;
}

function inRange([min, max]) {
  return min + random() * (max - min);
}

function buildBuilds() {
  const builds = [];
  for (const [lang, ranges] of Object.entries(BUILD_RANGES)) {
    const count = 1 + Math.floor(random() * MAX_BUILDS_PER_LANGUAGE);
    for (let index = 0; index < count; index += 1) {
      const isLatest = index === 0;
      builds.push({
        lang,
        built_at: new Date(FIRST_BUILD_AT_MS - index * MS_BETWEEN_BUILDS).toISOString(),
        commit: isLatest ? "8d41e07" : "1b7c9d3",
        dirty: lang === "python" && isLatest,
        build_seconds: round(inRange(ranges.seconds), 1),
        image_bytes: Math.round(inRange(ranges.mib) * MIB),
        engine: lang === "lua" && isLatest ? "podman" : "docker",
        host: lang === "rust" && isLatest ? DARWIN_HOST : LINUX_HOST,
      });
    }
  }
  return builds;
}

const defaultPath = join(dirname(fileURLToPath(import.meta.url)), "..", "public", "data", "runs.json");
// SAMPLE_OUTPUT writes to another file: the default path can hold the real runs.json.
const outputPath = process.env.SAMPLE_OUTPUT ?? defaultPath;
mkdirSync(dirname(outputPath), { recursive: true });
const file = { generated_at: GENERATED_AT, sample: true, runs: buildAllRuns(), builds: buildBuilds() };
writeFileSync(outputPath, JSON.stringify(file));
process.stdout.write(`Wrote ${file.runs.length} runs to ${outputPath}\n`);
