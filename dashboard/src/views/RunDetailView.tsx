import { DevBanner, EmptyNotice } from "../components/Notices";
import { RunCostLine } from "../components/RunCostLine";
import { RunMemoryBlock } from "../components/RunMemoryBlock";
import { RunHeader } from "../components/RunHeader";
import { StepTable } from "../components/StepTable";
import { TimelineChart } from "../components/TimelineChart";
import type { PricesFile, Run } from "../data/types";
import { useRunCostLine, useRunModel } from "../hooks/useViewModels";

const NO_TIMELINE_TEXT = "This run has no timeline data.";

export function RunDetailView({ run, prices }: { run: Run; prices: PricesFile | null }) {
  const model = useRunModel(run);
  const costLine = useRunCostLine(run, prices);

  return (
    <section aria-label="Run detail">
      {model.showDevBanner && <DevBanner />}
      <RunHeader run={run} />
      <RunCostLine text={costLine} />
      <RunMemoryBlock memory={model.memory} />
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
