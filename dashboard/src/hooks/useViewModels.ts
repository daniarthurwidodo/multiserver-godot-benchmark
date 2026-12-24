import { useMemo } from "react";
import type { Run } from "../data/types";
import { buildCompareModel, buildOverviewModel, buildRunModel } from "../logic/models";
import type { Filters } from "../logic/runs";

export function useOverviewModel(runs: Run[], filters: Filters) {
  return useMemo(() => buildOverviewModel(runs, filters), [runs, filters]);
}

export function useCompareModel(runs: Run[], filters: Filters) {
  return useMemo(() => buildCompareModel(runs, filters), [runs, filters]);
}

export function useRunModel(run: Run) {
  return useMemo(() => buildRunModel(run), [run]);
}
