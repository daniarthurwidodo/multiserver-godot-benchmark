import type { Run } from "../data/types";
import type { ExclusionReason } from "./constants";
import {
  countExclusions,
  filterCapacityRuns,
  hasDevelopmentRun,
  isDevelopmentRun,
  isStabilityRun,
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
import { summarizeLanguages, type LanguageSummary } from "./summary";
import {
  TIMELINE_METRICS,
  buildTimelineSeries,
  checkMemoryStability,
  type MemoryStability,
  type TimelineMetric,
  type TimelineSeries,
} from "./timeline";

export interface OverviewModel {
  matchingRuns: Run[];
  summaries: LanguageSummary[];
  exclusions: Record<ExclusionReason, number>;
  stabilityRuns: Run[];
  showDevBanner: boolean;
}

export function buildOverviewModel(runs: Run[], filters: Filters): OverviewModel {
  const matchingRuns = filterCapacityRuns(runs, filters);
  return {
    matchingRuns,
    summaries: summarizeLanguages(matchingRuns, filters.includeExcluded),
    exclusions: countExclusions(matchingRuns),
    stabilityRuns: runs.filter(isStabilityRun),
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
  memoryStability: MemoryStability | null;
  isStability: boolean;
  showDevBanner: boolean;
}

export function buildRunModel(run: Run): RunModel {
  return {
    timelineCharts: TIMELINE_METRICS.map((metric) => ({ metric, series: buildTimelineSeries(run, metric) })),
    hasTimeline: run.timeline.length > 0,
    memoryStability: checkMemoryStability(run),
    isStability: isStabilityRun(run),
    showDevBanner: isDevelopmentRun(run),
  };
}
