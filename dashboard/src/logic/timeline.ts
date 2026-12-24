import type { Run, TimelinePoint, TimelineSource } from "../data/types";
import {
  MICROSECONDS_PER_MILLISECOND,
  MILLISECONDS_PER_MINUTE,
  PERCENT_FACTOR,
  STABILITY_LAST_WINDOW_MINUTES,
  STABILITY_MAX_MEMORY_CHANGE,
  STABILITY_REFERENCE_END_MINUTE,
  STABILITY_REFERENCE_START_MINUTE,
} from "./constants";
import { mean } from "./stats";
import { bytesToMib, usToMs } from "./units";

export type TimelineMetricKey = "p99" | "clients" | "memory" | "cpu";

export interface TimelineMetric {
  key: TimelineMetricKey;
  title: string;
  unitLabel: string;
  source: TimelineSource;
  pick: (point: TimelinePoint) => number | null;
}

// CPU time per interval, as a share of one core.
function cpuPercentOfCore(point: TimelinePoint): number | null {
  if (point.interval_ms <= 0) return null;
  const intervalUs = point.interval_ms * MICROSECONDS_PER_MILLISECOND;
  return (point.cpu_usec / intervalUs) * PERCENT_FACTOR;
}

export const TIMELINE_METRICS: TimelineMetric[] = [
  { key: "p99", title: "p99 round-trip time", unitLabel: "ms", source: "loadgen", pick: (p) => (p.rtt_p99_us > 0 ? usToMs(p.rtt_p99_us) : null) },
  { key: "clients", title: "Clients", unitLabel: "clients", source: "loadgen", pick: (p) => p.clients },
  { key: "memory", title: "Server memory", unitLabel: "MiB", source: "server", pick: (p) => bytesToMib(p.mem_bytes) },
  { key: "cpu", title: "Server CPU", unitLabel: "% of one core", source: "server", pick: cpuPercentOfCore },
];

export interface TimelineChartPoint {
  minutes: number;
  value: number;
}

export interface StepBoundary {
  minutes: number;
  step: number;
}

export interface TimelineSeries {
  points: TimelineChartPoint[];
  boundaries: StepBoundary[];
}

const toMinutes = (elapsedMs: number): number => elapsedMs / MILLISECONDS_PER_MINUTE;

function sortedRows(run: Run, source: TimelineSource): TimelinePoint[] {
  return run.timeline.filter((point) => point.source === source).sort((a, b) => a.ts_ms - b.ts_ms);
}

function findBoundaries(rows: TimelinePoint[], originMs: number): StepBoundary[] {
  return rows
    .filter((row, index) => index === 0 || row.step !== rows[index - 1].step)
    .map((row) => ({ minutes: toMinutes(row.ts_ms - originMs), step: row.step }));
}

export function buildTimelineSeries(run: Run, metric: TimelineMetric): TimelineSeries {
  const rows = sortedRows(run, metric.source);
  if (rows.length === 0) return { points: [], boundaries: [] };
  const originMs = Math.min(...run.timeline.map((point) => point.ts_ms));
  const points: TimelineChartPoint[] = [];
  for (const row of rows) {
    const value = metric.pick(row);
    if (value !== null) points.push({ minutes: toMinutes(row.ts_ms - originMs), value });
  }
  return { points, boundaries: findBoundaries(rows, originMs) };
}

export interface MemoryStability {
  referenceMib: number;
  lastMib: number;
  changeFraction: number;
  isStable: boolean;
}

function meanMemoryMib(rows: TimelinePoint[], fromMinute: number, toMinute: number, originMs: number): number | null {
  const inWindow = rows.filter((row) => {
    const minute = toMinutes(row.ts_ms - originMs);
    return minute >= fromMinute && minute < toMinute;
  });
  return mean(inWindow.map((row) => bytesToMib(row.mem_bytes)));
}

// AC13: memory in the last 10 minutes against minutes 10 to 20. Null when the run is too short.
export function checkMemoryStability(run: Run): MemoryStability | null {
  const rows = sortedRows(run, "server").filter((row) => row.mem_bytes > 0);
  if (rows.length === 0) return null;
  const originMs = rows[0].ts_ms;
  const endMinute = toMinutes(rows[rows.length - 1].ts_ms - originMs);
  if (endMinute < STABILITY_REFERENCE_END_MINUTE) return null;
  const referenceMib = meanMemoryMib(rows, STABILITY_REFERENCE_START_MINUTE, STABILITY_REFERENCE_END_MINUTE, originMs);
  const lastMib = meanMemoryMib(rows, endMinute - STABILITY_LAST_WINDOW_MINUTES, Number.POSITIVE_INFINITY, originMs);
  if (referenceMib === null || lastMib === null || referenceMib === 0) return null;
  const changeFraction = (lastMib - referenceMib) / referenceMib;
  return { referenceMib, lastMib, changeFraction, isStable: Math.abs(changeFraction) <= STABILITY_MAX_MEMORY_CHANGE };
}
