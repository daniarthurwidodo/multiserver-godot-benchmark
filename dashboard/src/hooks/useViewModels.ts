import { useMemo } from "react";
import type { Build, PricesFile, Run, RunProgress } from "../data/types";
import { buildLatestBuildRows } from "../logic/builds";
import { buildCompareModel, buildCostModel, buildHardwareModel, buildOverviewModel, buildRunCostLine, buildRunModel } from "../logic/models";
import { buildProgressModel, type ProgressStatus } from "../logic/progress";
import type { Filters } from "../logic/runs";
import { orderLanguages } from "../logic/series";

export function useOverviewModel(runs: Run[], filters: Filters) {
  return useMemo(() => buildOverviewModel(runs, filters), [runs, filters]);
}

export function useCompareModel(runs: Run[], filters: Filters) {
  return useMemo(() => buildCompareModel(runs, filters), [runs, filters]);
}

export function useRunModel(run: Run) {
  return useMemo(() => buildRunModel(run), [run]);
}

export function useBuildRows(runs: Run[], builds: Build[]) {
  return useMemo(
    () => buildLatestBuildRows(builds, orderLanguages([...runs, ...builds].map((item) => item.lang))),
    [runs, builds],
  );
}

export function useProgressModel(progress: RunProgress | null, status: ProgressStatus, nowMs: number) {
  return useMemo(() => buildProgressModel(progress, status, nowMs), [progress, status, nowMs]);
}

export function useCostModel(runs: Run[], prices: PricesFile) {
  return useMemo(() => buildCostModel(runs, prices), [runs, prices]);
}

export function useRunCostLine(run: Run, prices: PricesFile | null) {
  return useMemo(() => buildRunCostLine(run, prices), [run, prices]);
}

export function useHardwareModel(runs: Run[], filters: Filters, requestedLang: string | null) {
  return useMemo(() => buildHardwareModel(runs, filters, requestedLang), [runs, filters, requestedLang]);
}
