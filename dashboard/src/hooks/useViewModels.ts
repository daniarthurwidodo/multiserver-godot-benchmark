import { useMemo } from "react";
import type { Build, Run } from "../data/types";
import { buildLatestBuildRows } from "../logic/builds";
import { buildCompareModel, buildOverviewModel, buildRunModel } from "../logic/models";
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
