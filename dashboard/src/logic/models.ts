import type { PricesFile, Run } from "../data/types";
import { buildBenchmarkCostRows, buildLanguageCostRows, buildRunCostText, type BenchmarkCostRow, type LanguageCostRow } from "./cost";
import type { ExclusionReason } from "./constants";
import {
  countExclusions,
  filterCapacityRuns,
  hasDevelopmentRun,
  isDevelopmentRun,
  selectComparedRuns,
  type Filters,
} from "./runs";
import {
  COMPARE_METRICS,
  buildCompareRows,
  getLanguages,
  getRttLimitMs,
  type CompareMetric,
  type CompareRow,
} from "./series";
import { buildHardwareBars, getHardwareLanguages, pickLanguage, type HardwareBar } from "./hardware";
import { getRunMemory, summarizeLanguageMemory, type LanguageMemory, type RunMemory } from "./memory";
import { summarizeLanguages, type LanguageSummary } from "./summary";
import {
  TIMELINE_METRICS,
  buildTimelineSeries,
  type TimelineMetric,
  type TimelineSeries,
} from "./timeline";

export interface OverviewModel {
  matchingRuns: Run[];
  summaries: LanguageSummary[];
  memory: LanguageMemory[];
  exclusions: Record<ExclusionReason, number>;
  showDevBanner: boolean;
}

export function buildOverviewModel(runs: Run[], filters: Filters): OverviewModel {
  const matchingRuns = filterCapacityRuns(runs, filters);
  return {
    matchingRuns,
    summaries: summarizeLanguages(matchingRuns, filters.includeExcluded),
    memory: summarizeLanguageMemory(matchingRuns, filters.includeExcluded),
    exclusions: countExclusions(matchingRuns),
    showDevBanner: hasDevelopmentRun(matchingRuns),
  };
}

export interface CompareChart {
  metric: CompareMetric;
  rows: CompareRow[];
}

export interface CompareModel {
  languages: string[];
  charts: CompareChart[];
  memory: LanguageMemory[];
  rttLimitMs: number | null;
  exclusions: Record<ExclusionReason, number>;
  comparedRunCount: number;
  showDevBanner: boolean;
}

export function buildCompareModel(runs: Run[], filters: Filters): CompareModel {
  const matchingRuns = filterCapacityRuns(runs, filters);
  const comparedRuns = selectComparedRuns(matchingRuns, filters.includeExcluded);
  return {
    languages: getLanguages(comparedRuns),
    charts: COMPARE_METRICS.map((metric) => ({ metric, rows: buildCompareRows(comparedRuns, metric) })),
    memory: summarizeLanguageMemory(matchingRuns, filters.includeExcluded),
    rttLimitMs: getRttLimitMs(comparedRuns),
    exclusions: countExclusions(matchingRuns),
    comparedRunCount: comparedRuns.length,
    showDevBanner: hasDevelopmentRun(comparedRuns),
  };
}

export interface TimelineChartModel {
  metric: TimelineMetric;
  series: TimelineSeries;
}

export interface RunModel {
  timelineCharts: TimelineChartModel[];
  hasTimeline: boolean;
  memory: RunMemory;
  showDevBanner: boolean;
}

export function buildRunModel(run: Run): RunModel {
  return {
    timelineCharts: TIMELINE_METRICS.map((metric) => ({ metric, series: buildTimelineSeries(run, metric) })),
    hasTimeline: run.timeline.length > 0,
    memory: getRunMemory(run),
    showDevBanner: isDevelopmentRun(run),
  };
}

export interface CostModel {
  rows: LanguageCostRow[];
  benchmarkRows: BenchmarkCostRow[];
  // True when a provider has no host label: its capacity is not hardware-specific.
  hasGenericHardware: boolean;
}

export function buildCostModel(runs: Run[], prices: PricesFile): CostModel {
  return {
    rows: buildLanguageCostRows(runs, prices),
    benchmarkRows: buildBenchmarkCostRows(prices),
    hasGenericHardware: prices.providers.some((provider) => provider.host_label === undefined),
  };
}

export const buildRunCostLine = (run: Run, prices: PricesFile | null): string | null =>
  prices === null ? null : buildRunCostText(run, prices);

export interface HardwareModel {
  languages: string[];
  lang: string | null;
  bars: HardwareBar[];
}

export function buildHardwareModel(runs: Run[], filters: Filters, requestedLang: string | null): HardwareModel {
  const options = { scenario: filters.scenario, transport: filters.transport, includeExcluded: filters.includeExcluded };
  const languages = getHardwareLanguages(runs, options);
  const lang = pickLanguage(requestedLang, languages);
  return { languages, lang, bars: lang === null ? [] : buildHardwareBars(runs, { ...options, lang }) };
}
