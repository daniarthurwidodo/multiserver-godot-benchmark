import { RunHeader } from "../components/RunHeader";
import { StepTable } from "../components/StepTable";
import { TimelineChart } from "../components/TimelineChart";
import { DevBanner, EmptyNotice } from "../components/Notices";
import type { Run } from "../data/types";
import { useRunModel } from "../hooks/useViewModels";
import { STABILITY_MAX_MEMORY_CHANGE } from "../logic/constants";
import { isDevelopmentRun } from "../logic/runs";
import { OVERVIEW_HREF } from "../logic/route";
import type { MemoryStability } from "../logic/timeline";
import { formatFractionAsPercent, formatMibValue } from "../logic/units";

const NO_TIMELINE_TEXT = "This run has no timeline data.";

function MemoryStabilityNotice({ stability }: { stability: MemoryStability }) {
  const limitText = formatFractionAsPercent(STABILITY_MAX_MEMORY_CHANGE);
  const verdict = stability.isStable ? "✔ pass" : "✖ FAIL";
  return (
    <p className={stability.isStable ? "notice" : "notice notice-error"} role="status">
      AC13 memory check: {verdict}. Minutes 10 to 20: {formatMibValue(stability.referenceMib)} MiB. Last 10 minutes:{" "}
      {formatMibValue(stability.lastMib)} MiB. Change {formatFractionAsPercent(stability.changeFraction)} % (limit {limitText} %).
    </p>
  );
}

export function RunDetailView({ run }: { run: Run }) {
  const model = useRunModel(run);

  return (
    <section aria-label="Run detail">
      {isDevelopmentRun(run) && <DevBanner />}
      <RunHeader run={run} />
      {model.memoryStability && <MemoryStabilityNotice stability={model.memoryStability} />}
      <StepTable steps={run.steps} />
      <h3>Timeline</h3>
      {model.hasTimeline ? (
        model.timelineCharts.map(({ metric, series }) => (
          <TimelineChart key={metric.key} title={metric.title} unitLabel={metric.unitLabel} series={series} />
        ))
      ) : (
        <EmptyNotice text={NO_TIMELINE_TEXT} />
      )}
    </section>
  );
}

export function RunNotFound({ runName }: { runName: string }) {
  return (
    <p className="notice notice-error" role="alert">
      No run named "{runName}". <a href={OVERVIEW_HREF}>Back to the overview</a>.
    </p>
  );
}
