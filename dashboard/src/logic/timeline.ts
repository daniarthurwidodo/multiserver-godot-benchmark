import type { Run, TimelinePoint, TimelineSource } from "../data/types";
import {
  MICROSECONDS_PER_MILLISECOND,
  MILLISECONDS_PER_MINUTE,
  PERCENT_FACTOR,
} from "./constants";
import { bytesToMib, isKnownBytes, usToMs } from "./units";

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
  { key: "memory", title: "Server memory", unitLabel: "MiB", source: "server", pick: (p) => (isKnownBytes(p.mem_bytes) ? bytesToMib(p.mem_bytes) : null) },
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
