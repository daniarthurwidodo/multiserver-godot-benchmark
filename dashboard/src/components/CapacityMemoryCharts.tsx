import { useLogScale } from "../hooks/useLogScale";
import { buildMemoryBars, MEMORY_CHARTS, type LanguageMemory, type MemoryChart } from "../logic/memory";
import { LogScaleToggle } from "./LogScaleToggle";
import { MemoryBarChart } from "./MemoryBarChart";

function CapacityMemoryChart({ memory, chart }: { memory: LanguageMemory[]; chart: MemoryChart }) {
  const logScale = useLogScale();
  return (
    <MemoryBarChart
      title={chart.title}
      unitLabel={chart.unitLabel}
      bars={buildMemoryBars(memory, chart)}
      isLogScale={logScale.isLogScale}
      controls={<LogScaleToggle {...logScale} />}
    />
  );
}

export function CapacityMemoryCharts({ memory }: { memory: LanguageMemory[] }) {
  if (memory.length === 0) return null;
  return (
    <>
      {MEMORY_CHARTS.map((chart) => (
        <CapacityMemoryChart key={chart.key} memory={memory} chart={chart} />
      ))}
    </>
  );
}
