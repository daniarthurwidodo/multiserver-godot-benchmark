import type { Run, Scenario, Transport } from "../data/types";
import { REFERENCE_OS, STABILITY_RUN_MIN_SECONDS, type ExclusionReason } from "./constants";
import { groupBy } from "./stats";

export interface Filters {
  scenario: Scenario;
  transport: Transport;
  vcpu: number;
  includeExcluded: boolean;
}

export const isDevelopmentRun = (run: Run): boolean => run.host.os !== REFERENCE_OS;

// A stability run has one long step. It checks AC12 and AC13, not capacity.
export const isStabilityRun = (run: Run): boolean =>
  run.steps.length > 0 && run.steps.every((step) => step.seconds >= STABILITY_RUN_MIN_SECONDS);

const EXCLUSION_RULES: { reason: ExclusionReason; applies: (run: Run) => boolean }[] = [
  { reason: "invalid", applies: (run) => !run.valid },
  { reason: "dirty", applies: (run) => run.dirty },
  { reason: "development", applies: isDevelopmentRun },
];

export function getExclusionReasons(run: Run): ExclusionReason[] {
  return EXCLUSION_RULES.filter((rule) => rule.applies(run)).map((rule) => rule.reason);
}

export const isComparable = (run: Run): boolean => getExclusionReasons(run).length === 0;

export const hasDevelopmentRun = (runs: Run[]): boolean => runs.some(isDevelopmentRun);

export function filterCapacityRuns(runs: Run[], filters: Filters): Run[] {
  return runs.filter(
    (run) =>
      !isStabilityRun(run) &&
      run.scenario === filters.scenario &&
      run.transport === filters.transport &&
      run.vcpu === filters.vcpu,
  );
}

export const selectComparedRuns = (runs: Run[], includeExcluded: boolean): Run[] =>
  includeExcluded ? runs : runs.filter(isComparable);

export function countExclusions(runs: Run[]): Record<ExclusionReason, number> {
  const counts: Record<ExclusionReason, number> = { invalid: 0, dirty: 0, development: 0 };
  for (const run of runs) {
    for (const reason of getExclusionReasons(run)) counts[reason] += 1;
  }
  return counts;
}

export const groupRunsByLanguage = (runs: Run[]): Map<string, Run[]> => groupBy(runs, (run) => run.lang);

export function findRun(runs: Run[], runName: string): Run | undefined {
  return runs.find((run) => run.run_name === runName);
}
