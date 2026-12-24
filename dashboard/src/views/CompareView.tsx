import { useState } from "react";
import { ExclusionNotice } from "../components/ExclusionNotice";
import { FilterBar } from "../components/FilterBar";
import { LanguageLineChart } from "../components/LanguageLineChart";
import { DevBanner, EmptyNotice } from "../components/Notices";
import type { Run } from "../data/types";
import type { FilterState } from "../hooks/useFilters";
import { useCompareModel } from "../hooks/useViewModels";
import type { Filters } from "../logic/runs";
import type { CompareMetricKey } from "../logic/series";

const NO_MATCH_TEXT = "No runs are compared for these filters.";
const LOG_SCALE_METRIC: CompareMetricKey = "p99";

interface CompareViewProps {
  runs: Run[];
  filters: Filters;
  filterState: FilterState;
}

export function CompareView({ runs, filters, filterState }: CompareViewProps) {
  const model = useCompareModel(runs, filters);
  const [isLogScale, setIsLogScale] = useState(false);

  const logToggle = (
    <label className="checkbox-label">
      <input type="checkbox" checked={isLogScale} onChange={(event) => setIsLogScale(event.target.checked)} />
      Log scale
    </label>
  );

  return (
    <section aria-labelledby="compare-title">
      <h2 id="compare-title">Compare languages</h2>
      {model.showDevBanner && <DevBanner />}
      <FilterBar filters={filters} options={filterState.options} onChange={filterState.update} />
      <ExclusionNotice counts={model.exclusions} isIncluded={filters.includeExcluded} />
      {model.comparedRunCount === 0 ? (
        <EmptyNotice text={NO_MATCH_TEXT} />
      ) : (
        model.charts.map(({ metric, rows }) => {
          const isLatency = metric.key === LOG_SCALE_METRIC;
          return (
            <LanguageLineChart
              key={metric.key}
              title={metric.title}
              unitLabel={metric.unitLabel}
              rows={rows}
              languages={model.languages}
              limitMs={isLatency ? model.rttLimitMs : null}
              isLogScale={isLatency && isLogScale}
              controls={isLatency ? logToggle : undefined}
            />
          );
        })
      )}
    </section>
  );
}
