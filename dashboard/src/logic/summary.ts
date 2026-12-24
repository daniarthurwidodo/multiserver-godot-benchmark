import type { Run } from "../data/types";
import { RERUN_P99_VARIATION_THRESHOLD, type SummaryFlag } from "./constants";
import { groupRunsByLanguage, isDevelopmentRun, selectComparedRuns } from "./runs";
import { median, relativeSpread } from "./stats";

export interface LanguageSummary {
  lang: string;
  includedRuns: number;
  excludedRuns: number;
  medianCapacity: number | null;
  minCapacity: number | null;
  maxCapacity: number | null;
  p99AtCapacityUs: number | null;
  flags: SummaryFlag[];
}

export function getP99AtCapacityUs(run: Run): number | null {
  const capacityStep = run.steps.find((step) => step.passed && step.clients === run.capacity_clients);
  return capacityStep ? capacityStep.rtt_p99_us : null;
}

export const needsRerun = (p99Values: number[]): boolean =>
  relativeSpread(p99Values) > RERUN_P99_VARIATION_THRESHOLD;

function collectFlags(allRuns: Run[], includedRuns: Run[], p99Values: number[]): SummaryFlag[] {
  const flagChecks: [SummaryFlag, boolean][] = [
    ["rerun_needed", needsRerun(p99Values)],
    ["limit_not_found", includedRuns.some((run) => !run.limit_found)],
    ["dev_only", allRuns.some(isDevelopmentRun)],
    ["invalid", allRuns.some((run) => !run.valid)],
    ["dirty", allRuns.some((run) => run.dirty)],
  ];
  return flagChecks.filter(([, isRaised]) => isRaised).map(([flag]) => flag);
}

function summarizeLanguage(lang: string, allRuns: Run[], includeExcluded: boolean): LanguageSummary {
  const includedRuns = selectComparedRuns(allRuns, includeExcluded);
  const capacities = includedRuns.map((run) => run.capacity_clients);
  const p99Values = includedRuns.map(getP99AtCapacityUs).filter((value) => value !== null);
  return {
    lang,
    includedRuns: includedRuns.length,
    excludedRuns: allRuns.length - includedRuns.length,
    medianCapacity: median(capacities),
    minCapacity: capacities.length > 0 ? Math.min(...capacities) : null,
    maxCapacity: capacities.length > 0 ? Math.max(...capacities) : null,
    p99AtCapacityUs: median(p99Values),
    flags: collectFlags(allRuns, includedRuns, p99Values),
  };
}

// Array.prototype.sort is stable, so equal capacities keep the order of first appearance.
function byCapacityDescending(a: LanguageSummary, b: LanguageSummary): number {
  if (a.medianCapacity === b.medianCapacity) return 0;
  if (a.medianCapacity === null) return 1;
  if (b.medianCapacity === null) return -1;
  return b.medianCapacity - a.medianCapacity;
}

export function summarizeLanguages(runs: Run[], includeExcluded: boolean): LanguageSummary[] {
  const summaries = [...groupRunsByLanguage(runs)].map(([lang, langRuns]) =>
    summarizeLanguage(lang, langRuns, includeExcluded),
  );
  return summaries.sort(byCapacityDescending);
}
