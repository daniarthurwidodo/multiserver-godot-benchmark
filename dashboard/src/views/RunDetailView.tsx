import { MemoryStabilityNotice } from "../components/MemoryStabilityNotice";
import { DevBanner, EmptyNotice } from "../components/Notices";
import { RunHeader } from "../components/RunHeader";
import { StepTable } from "../components/StepTable";
import { TimelineChart } from "../components/TimelineChart";
import type { Run } from "../data/types";
import { useRunModel } from "../hooks/useViewModels";

const NO_TIMELINE_TEXT = "This run has no timeline data.";

export function RunDetailView({ run }: { run: Run }) {
  const model = useRunModel(run);

  return (
    <section aria-label="Run detail">
      {model.showDevBanner && <DevBanner />}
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
