import { BuildTable } from "../components/BuildTable";
import { CapacityBarChart } from "../components/CapacityBarChart";
import { CapacityTable } from "../components/CapacityTable";
import { ExclusionNotice } from "../components/ExclusionNotice";
import { FilterBar } from "../components/FilterBar";
import { DevBanner, EmptyNotice } from "../components/Notices";
import { RunListTable } from "../components/RunListTable";
import type { Build, Run } from "../data/types";
import type { FilterState } from "../hooks/useFilters";
import { useBuildRows, useOverviewModel } from "../hooks/useViewModels";
import { EMPTY_STATE_TEXT } from "../logic/constants";
import type { Filters } from "../logic/runs";

const NO_MATCH_TEXT = "No runs match these filters.";

interface OverviewViewProps {
  runs: Run[];
  builds: Build[];
  filters: Filters;
  filterState: FilterState;
}

export function OverviewView({ runs, builds, filters, filterState }: OverviewViewProps) {
  const model = useOverviewModel(runs, filters);
  const buildRows = useBuildRows(runs, builds);
  const hasMatchingRuns = model.matchingRuns.length > 0;

  return (
    <section aria-labelledby="overview-title">
      <h2 id="overview-title">Capacity overview</h2>
      {model.showDevBanner && <DevBanner />}
      <FilterBar filters={filters} options={filterState.options} onChange={filterState.update} />
      <ExclusionNotice counts={model.exclusions} isIncluded={filters.includeExcluded} />
      {hasMatchingRuns ? (
        <>
          <CapacityBarChart summaries={model.summaries} />
          <CapacityTable summaries={model.summaries} />
        </>
      ) : (
        <EmptyNotice text={NO_MATCH_TEXT} />
      )}
      <BuildTable rows={buildRows} />
      {hasMatchingRuns && <RunListTable caption="All runs for these filters" runs={model.matchingRuns} />}
      {model.stabilityRuns.length > 0 && (
        <RunListTable caption="Stability runs (1 hour, AC12 and AC13)" runs={model.stabilityRuns} />
      )}
    </section>
  );
}

export function EmptyDataView() {
  return <EmptyNotice text={EMPTY_STATE_TEXT} />;
}
