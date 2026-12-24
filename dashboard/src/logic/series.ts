import type { Run, Step } from "../data/types";
import { LANGUAGE_ORDER } from "./constants";
import { median } from "./stats";
import { bytesToMib, fractionToPercent, isKnownBytes, usToMs } from "./units";

export const CLIENTS_KEY = "clients";

export type CompareMetricKey = "p99" | "cpu" | "memory" | "gc" | "loss";

export interface CompareMetric {
  key: CompareMetricKey;
  title: string;
  unitLabel: string;
  // Null when the step has no value (for example unknown memory). The chart skips it.
  pick: (step: Step) => number | null;
}

export const COMPARE_METRICS: CompareMetric[] = [
  { key: "p99", title: "p99 round-trip time", unitLabel: "ms", pick: (step) => usToMs(step.rtt_p99_us) },
  { key: "cpu", title: "Server CPU", unitLabel: "%", pick: (step) => step.server_cpu_percent },
  { key: "memory", title: "Server memory peak", unitLabel: "MiB", pick: (step) => (isKnownBytes(step.server_mem_peak_bytes) ? bytesToMib(step.server_mem_peak_bytes) : null) },
  { key: "gc", title: "GC pause max", unitLabel: "µs", pick: (step) => step.server_gc_pause_max_us },
  { key: "loss", title: "Packet loss", unitLabel: "%", pick: (step) => fractionToPercent(step.loss_rate) },
];

// One row per client count. Each language key holds the median over its runs.
export type CompareRow = Record<string, number>;

export function orderLanguages(languages: Iterable<string>): string[] {
  const present = new Set(languages);
  const known = LANGUAGE_ORDER.filter((lang) => present.has(lang));
  const unknown = [...present].filter((lang) => !LANGUAGE_ORDER.includes(lang)).sort();
  return [...known, ...unknown];
}

export const getLanguages = (runs: Run[]): string[] => orderLanguages(runs.map((run) => run.lang));

export function buildCompareRows(runs: Run[], metric: CompareMetric): CompareRow[] {
  const samples = new Map<number, Map<string, number[]>>();
  const points = runs.flatMap((run) =>
    run.steps.map((step) => ({ lang: run.lang, clients: step.clients, value: metric.pick(step) })),
  );
  for (const { lang, clients, value } of points) {
    if (value === null) continue;
    const byLang = samples.get(clients) ?? new Map<string, number[]>();
    byLang.set(lang, [...(byLang.get(lang) ?? []), value]);
    samples.set(clients, byLang);
  }
  return [...samples]
    .sort(([clientsA], [clientsB]) => clientsA - clientsB)
    .map(([clients, byLang]) => toRow(clients, byLang));
}

function toRow(clients: number, byLang: Map<string, number[]>): CompareRow {
  const row: CompareRow = { [CLIENTS_KEY]: clients };
  for (const [lang, values] of byLang) row[lang] = median(values) ?? 0;
  return row;
}

export function getRttLimitMs(runs: Run[]): number | null {
  const limits = runs.map((run) => run.limits.rtt_p99_us).filter((limit) => limit > 0);
  const limitUs = median(limits);
  return limitUs === null ? null : usToMs(limitUs);
}
