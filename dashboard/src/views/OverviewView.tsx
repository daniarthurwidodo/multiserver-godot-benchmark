import { CapacityBarChart } from "../components/CapacityBarChart";
import { CapacityTable } from "../components/CapacityTable";
import { ExclusionNotice } from "../components/ExclusionNotice";
import { FilterBar } from "../components/FilterBar";
import { DevBanner, EmptyNotice } from "../components/Notices";
import { RunListTable } from "../components/RunListTable";
import type { Run } from "../data/types";
import type { FilterState } from "../hooks/useFilters";
import { useOverviewModel } from "../hooks/useViewModels";
import { EMPTY_STATE_TEXT } from "../logic/constants";
import type { Filters } from "../logic/runs";

const NO_MATCH_TEXT = "No runs match these filters.";

interface OverviewViewProps {
  runs: Run[];
  filters: Filters;
  filterState: FilterState;
}

export function OverviewView({ runs, filters, filterState }: OverviewViewProps) {
  const model = useOverviewModel(runs, filters);

  return (
    <section aria-labelledby="overview-title">
      <h2 id="overview-title">Capacity overview</h2>
      {model.showDevBanner && <DevBanner />}
      <FilterBar filters={filters} options={filterState.options} onChange={filterState.update} />
      <ExclusionNotice counts={model.exclusions} isIncluded={filters.includeExcluded} />
      {model.matchingRuns.length === 0 ? (
        <EmptyNotice text={NO_MATCH_TEXT} />
      ) : (
        <>
          <CapacityBarChart summaries={model.summaries} />
          <CapacityTable summaries={model.summaries} />
          <RunListTable caption="All runs for these filters" runs={model.matchingRuns} />
        </>
      )}
      {model.stabilityRuns.length > 0 && (
        <RunListTable caption="Stability runs (1 hour, AC12 and AC13)" runs={model.stabilityRuns} />
      )}
    </section>
  );
}

export function EmptyDataView() {
  return <EmptyNotice text={EMPTY_STATE_TEXT} />;
}
