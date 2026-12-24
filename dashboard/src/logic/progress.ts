import type { ProgressState, RunProgress, RunQueue } from "../data/types";
import {
  MILLISECONDS_PER_SECOND,
  PERCENT_FACTOR,
  PROGRESS_STALE_AFTER_MS,
  PROGRESS_VISIBLE_AFTER_END_MS,
  SCENARIO_LABELS,
  SECONDS_PER_HOUR,
  SECONDS_PER_MINUTE,
  SECONDS_PAD_WIDTH,
  TRANSPORT_LABELS,
} from "./constants";
import { languageLabel, vcpuLabel } from "./language";
import { formatInteger, formatMibOrNa, formatMs, isKnownBytes, withUnit } from "./units";

export type ProgressStatus = "none" | "running" | "stale" | "finished" | "failed";
export type VisibleProgressStatus = Exclude<ProgressStatus, "none">;
export type ProgressTone = "info" | "warn" | "ok" | "bad";

const NO_P99_TEXT = "none yet";
const NO_STEP_TEXT = "Waiting for the first step";
const SUMMARY_SEPARATOR = " · ";

const ageMs = (progress: RunProgress, nowMs: number): number => nowMs - Date.parse(progress.updated_at);

// A finished or failed run stays visible for a short time only.
const END_STATE_STATUS: Record<Exclude<ProgressState, "running">, VisibleProgressStatus> = {
  finished: "finished",
  failed: "failed",
};

export function getProgressStatus(progress: RunProgress | null, nowMs: number): ProgressStatus {
  if (progress === null || Number.isNaN(Date.parse(progress.updated_at))) return "none";
  const age = ageMs(progress, nowMs);
  if (progress.state === "running") return age > PROGRESS_STALE_AFTER_MS ? "stale" : "running";
  return age < PROGRESS_VISIBLE_AFTER_END_MS ? END_STATE_STATUS[progress.state] : "none";
}

const clampPercent = (percent: number): number => Math.min(PERCENT_FACTOR, Math.max(0, percent));

export function getPercentDone(progress: RunProgress): number {
  if (progress.state === "finished") return PERCENT_FACTOR;
  const hasMaxClients = progress.max_clients > 0;
  const done = hasMaxClients ? progress.clients / progress.max_clients : progress.step / progress.steps_planned;
  return Number.isFinite(done) ? clampPercent(done * PERCENT_FACTOR) : 0;
}

export function formatElapsed(totalSeconds: number): string {
  const whole = Number.isFinite(totalSeconds) ? Math.max(0, Math.floor(totalSeconds)) : 0;
  const hours = Math.floor(whole / SECONDS_PER_HOUR);
  const minutes = Math.floor((whole % SECONDS_PER_HOUR) / SECONDS_PER_MINUTE);
  const seconds = String(whole % SECONDS_PER_MINUTE).padStart(SECONDS_PAD_WIDTH, "0");
  if (hours === 0) return `${minutes}:${seconds}`;
  return `${hours}:${String(minutes).padStart(SECONDS_PAD_WIDTH, "0")}:${seconds}`;
}

export function getStepLabel(progress: RunProgress): string {
  if (progress.step <= 0) return NO_STEP_TEXT;
  const stepSeconds = `${Math.round(progress.step_elapsed_seconds)} s of ${Math.round(progress.step_seconds)} s`;
  return `Step ${progress.step} of up to ${progress.steps_planned}, ${formatInteger(progress.clients)} clients, ${stepSeconds}`;
}

export const formatLastP99 = (microseconds: number): string =>
  microseconds > 0 ? `${formatMs(microseconds)} ms` : NO_P99_TEXT;

export const formatQueue = (queue: RunQueue | null | undefined): string | null =>
  queue ? `Run ${queue.index} of ${queue.total}` : null;

const labelOrRaw = (labels: Record<string, string>, key: string): string => labels[key] ?? key;

export function formatRunSummary(progress: RunProgress): string {
  return [
    languageLabel(progress.lang),
    labelOrRaw(SCENARIO_LABELS, progress.scenario),
    labelOrRaw(TRANSPORT_LABELS, progress.transport),
    vcpuLabel(progress.vcpu),
  ].join(SUMMARY_SEPARATOR);
}

export const getAgeSeconds = (progress: RunProgress, nowMs: number): number =>
  Math.max(0, Math.floor(ageMs(progress, nowMs) / MILLISECONDS_PER_SECOND));

const STATUS_STYLE: Record<VisibleProgressStatus, { tone: ProgressTone; icon: string }> = {
  running: { tone: "info", icon: "▶" },
  stale: { tone: "warn", icon: "⚠" },
  finished: { tone: "ok", icon: "✔" },
  failed: { tone: "bad", icon: "✖" },
};

// The announcement is stable text, so a screen reader speaks it only when the status changes.
function getAnnouncement(progress: RunProgress, status: VisibleProgressStatus): string {
  const announcements: Record<VisibleProgressStatus, string> = {
    running: "Run in progress",
    stale: "No update: the run may have stopped",
    finished: `Run finished: capacity ${formatInteger(progress.capacity_clients ?? 0)} clients`,
    failed: progress.message ? `Run failed: ${progress.message}` : "Run failed",
  };
  return announcements[status];
}

function getTitle(progress: RunProgress, status: VisibleProgressStatus, nowMs: number): string {
  if (status !== "stale") return getAnnouncement(progress, status);
  return `No update for ${getAgeSeconds(progress, nowMs)} s: the run may have stopped`;
}

export interface ProgressModel {
  tone: ProgressTone;
  icon: string;
  title: string;
  announcement: string;
  runName: string;
  summary: string;
  percent: number;
  stepLabel: string;
  elapsedText: string;
  lastP99Text: string;
  errorsText: string;
  // Null when the writer sends no memory value.
  memoryText: string | null;
  queueText: string | null;
}

export function buildProgressModel(
  progress: RunProgress | null,
  status: ProgressStatus,
  nowMs: number,
): ProgressModel | null {
  if (progress === null || status === "none") return null;
  return {
    ...STATUS_STYLE[status],
    title: getTitle(progress, status, nowMs),
    announcement: getAnnouncement(progress, status),
    runName: progress.run_name,
    summary: formatRunSummary(progress),
    percent: Math.round(getPercentDone(progress)),
    stepLabel: getStepLabel(progress),
    elapsedText: formatElapsed(progress.elapsed_seconds),
    lastP99Text: formatLastP99(progress.last_p99_us),
    errorsText: formatInteger(progress.errors),
    memoryText: isKnownBytes(progress.server_mem_bytes) ? withUnit(formatMibOrNa(progress.server_mem_bytes), "MiB") : null,
    queueText: formatQueue(progress.queue),
  };
}

export interface ProgressKey {
  runName: string;
  state: ProgressState;
}

// The results change when another run starts or when a run ends well.
export function shouldRefreshRuns(previous: ProgressKey | null, current: ProgressKey | null): boolean {
  if (previous === null || current === null) return false;
  if (previous.runName !== current.runName) return true;
  return previous.state !== current.state && current.state === "finished";
}
