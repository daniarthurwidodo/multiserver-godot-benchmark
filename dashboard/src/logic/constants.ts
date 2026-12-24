import type { Scenario, Transport } from "../data/types";

export const REFERENCE_OS = "linux";
export const RERUN_P99_VARIATION_THRESHOLD = 0.15;

export const SECONDS_PER_MINUTE = 60;
export const SECONDS_PAD_WIDTH = 2;
export const MILLISECONDS_PER_SECOND = 1000;
export const SECONDS_PER_HOUR = 3600;
export const PROGRESS_POLL_INTERVAL_MS = 2000;
export const PROGRESS_STALE_AFTER_MS = 15_000;
export const PROGRESS_VISIBLE_AFTER_END_MS = 10 * 60_000;
export const MICROSECONDS_PER_MILLISECOND = 1000;
export const MICROSECONDS_PER_SECOND = 1_000_000;
export const MILLISECONDS_PER_MINUTE = 60_000;
export const BYTES_PER_KIB = 1024;
export const BYTES_PER_MIB = 1024 * 1024;
export const BYTES_PER_GIB = 1024 ** 3;
export const PERCENT_FACTOR = 100;

export const MS_DECIMALS = 2;
export const MIB_DECIMALS = 1;
export const KIB_DECIMALS = 1;
export const CPU_DECIMALS = 1;
export const PERCENT_DECIMALS = 2;
export const AXIS_INTEGER_FROM = 100;

export const DEV_BANNER_TEXT = "Development run, not a valid benchmark";
export const SAMPLE_BANNER_TEXT = "SAMPLE DATA";
export const EMPTY_STATE_TEXT =
  "No runs yet. Run `make bench SCENARIO=scenarios/echo-udp.json`, then `make dashboard-data`.";
export const COST_SCENARIO: Scenario = "echo";
export const COST_TRANSPORT: Transport = "udp";
export const COST_VCPU = 4;
export const COST_PLAYERS_UNIT = 1000;
export const MONEY_DECIMALS = 2;
export const UNIT_PRICE_DECIMALS = 4;
export const PRICE_NOT_SET_TEXT = "price not set";
export const BANDWIDTH_NOTE =
  "Bandwidth counts only data that the server sends to the internet. Echo traffic is small: games with broadcast (room) send much more. The benchmark itself runs on a private network in one region: no internet traffic. GB means GiB (1024^3 bytes). The bytes include the IP and transport headers (28 bytes for each UDP packet, 52 for each WebSocket packet). TCP acks and small frames make the real number for WebSocket higher.";
export const MBIT_DECIMALS = 2;
export const RATIO_DECIMALS = 1;
export const BITS_PER_BYTE = 8;
export const BITS_PER_MBIT = 1_000_000;
// Header bytes that a provider bills on top of the application bytes: IPv4 + UDP, and IPv4 + TCP with options.
export const WIRE_HEADER_BYTES: Record<Transport, number> = { udp: 28, ws: 52 };
export const APPLICATION_BYTES_LABEL = "application bytes only (lower bound)";
export const NO_HARDWARE_RUN_TEXT = "no run on this hardware";
export const NO_COST_RUN_TEXT = "no valid 4 vCPU UDP echo run";
export const UNLABELLED_HOST_TEXT = "unlabelled";
export const COST_DISCLAIMER = "Estimate. One server instance. Mac and Docker Desktop runs are for development only.";
export const NO_PRICES_TEXT = "No prices.json found. Add public/data/prices.json to see the cost views.";
export const NOT_AVAILABLE_TEXT = "n/a";
export const PROCESS_MEMORY_NOTE = "Process memory, not a container value.";
export const UNKNOWN_VCPU_LABEL = "unknown";

export const SCENARIO_LABELS: Record<Scenario, string> = {
  echo: "Echo",
  room: "Room",
  fighting: "Fighting",
  racing: "Racing",
  battle_royale: "Battle royale",
};

export const TRANSPORT_LABELS: Record<Transport, string> = { udp: "UDP", ws: "WebSocket" };

export const LANGUAGE_ORDER = ["java", "node", "go", "rust", "csharp", "lua", "python"];

export const LANGUAGE_LABELS: Record<string, string> = {
  java: "Java",
  node: "Node.js",
  go: "Go",
  rust: "Rust",
  csharp: "C#",
  lua: "Lua",
  python: "Python",
};

// Okabe-Ito palette: safe for the common kinds of colour blindness.
export const LANGUAGE_COLORS: Record<string, string> = {
  java: "#E69F00",
  node: "#56B4E9",
  go: "#009E73",
  rust: "#D55E00",
  csharp: "#0072B2",
  lua: "#CC79A7",
  python: "#8C8C8C",
};
// One fixed colour for each provider (Okabe-Ito).
export const PROVIDER_COLORS: Record<string, string> = { aws: "#E69F00", digitalocean: "#0072B2", tencent: "#009E73" };
export const FALLBACK_PROVIDER_COLOR = "#7A7A7A";
export const FALLBACK_LANGUAGE_COLOR = "#7A7A7A";

export type ExclusionReason = "invalid" | "dirty" | "development";
export type SummaryFlag = "rerun_needed" | "limit_not_found" | "dev_only" | "invalid" | "dirty";

export const FLAG_LABELS: Record<SummaryFlag, string> = {
  rerun_needed: "rerun needed",
  limit_not_found: "limit not found",
  dev_only: "dev only",
  invalid: "invalid",
  dirty: "dirty",
};
