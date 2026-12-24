import type { Run } from "../data/types";
import { findCapacityStep, groupRunsByLanguage, selectComparedRuns } from "./runs";
import { orderLanguages } from "./series";
import { median } from "./stats";
import { bytesToKib, bytesToMib, isKnownBytes } from "./units";

// Memory of one run at its capacity step. Null means unknown.
export interface RunMemory {
  idleBytes: number | null;
  peakBytes: number | null;
  perClientBytes: number | null;
  capacityClients: number | null;
  isProcessSource: boolean;
}

const PROCESS_SOURCE = "process";

const knownOrNull = (bytes: number | undefined): number | null => (isKnownBytes(bytes) ? bytes : null);

export function getRunMemory(run: Run): RunMemory {
  const step = findCapacityStep(run);
  return {
    idleBytes: knownOrNull(run.server_mem_idle_bytes),
    peakBytes: knownOrNull(step?.server_mem_peak_bytes),
    perClientBytes: knownOrNull(step?.server_mem_per_client_bytes),
    capacityClients: step ? step.clients : null,
    isProcessSource: step?.mem_source === PROCESS_SOURCE,
  };
}

export interface LanguageMemory {
  lang: string;
  peakBytes: number | null;
  perClientBytes: number | null;
}

const medianOfKnown = (values: (number | null)[]): number | null =>
  median(values.filter((value) => value !== null));

// One entry for each language that has a matching run, also when all its values are unknown.
export function summarizeLanguageMemory(runs: Run[], includeExcluded: boolean): LanguageMemory[] {
  const byLang = groupRunsByLanguage(runs);
  return orderLanguages(byLang.keys()).map((lang) => {
    const memories = selectComparedRuns(byLang.get(lang) ?? [], includeExcluded).map(getRunMemory);
    return {
      lang,
      peakBytes: medianOfKnown(memories.map((memory) => memory.peakBytes)),
      perClientBytes: medianOfKnown(memories.map((memory) => memory.perClientBytes)),
    };
  });
}

export type MemoryChartKey = "peak" | "perClient";

export interface MemoryChart {
  key: MemoryChartKey;
  title: string;
  unitLabel: string;
  pick: (memory: LanguageMemory) => number | null;
}

const convertOrNull = (bytes: number | null, convert: (bytes: number) => number): number | null =>
  bytes === null ? null : convert(bytes);

export const MEMORY_CHARTS: MemoryChart[] = [
  { key: "perClient", title: "RAM per client at capacity", unitLabel: "KiB", pick: (memory) => convertOrNull(memory.perClientBytes, bytesToKib) },
  { key: "peak", title: "Server RAM at capacity", unitLabel: "MiB", pick: (memory) => convertOrNull(memory.peakBytes, bytesToMib) },
];

export interface MemoryBar {
  lang: string;
  value: number | null;
}

export const buildMemoryBars = (memory: LanguageMemory[], chart: MemoryChart): MemoryBar[] =>
  memory.map((entry) => ({ lang: entry.lang, value: chart.pick(entry) }));
