import { CartesianGrid, Line, LineChart, ReferenceLine, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import type { TimelineSeries } from "../logic/timeline";
import { formatAxisValue } from "../logic/units";
import { ChartFrame } from "./ChartFrame";

interface TimelineChartProps {
  title: string;
  unitLabel: string;
  series: TimelineSeries;
}

const TICK_DECIMALS = 1;
const TOOLTIP_DECIMALS = 2;
const LINE_COLOR = "var(--accent)";

export function TimelineChart({ title, unitLabel, series }: TimelineChartProps) {
  const { points, boundaries } = series;
  return (
    <ChartFrame title={`${title} (${unitLabel})`} description={`${points.length} samples over time, ${boundaries.length} step starts marked.`}>
      {points.length === 0 ? (
        <p className="notice">No samples for this chart.</p>
      ) : (
        <ResponsiveContainer width="100%" height="100%">
          <LineChart data={points} margin={{ top: 12, right: 24, bottom: 20, left: 8 }}>
            <CartesianGrid strokeDasharray="3 3" />
            <XAxis dataKey="minutes" type="number" domain={[0, "dataMax"]} tickFormatter={(value: number) => value.toFixed(TICK_DECIMALS)} label={{ value: "minutes", position: "insideBottom", offset: -12 }} />
            <YAxis domain={["auto", "auto"]} tickFormatter={formatAxisValue} width={64} />
            <Tooltip formatter={(value: unknown) => [`${Number(value).toFixed(TOOLTIP_DECIMALS)} ${unitLabel}`, title]} labelFormatter={(minutes: unknown) => `${Number(minutes).toFixed(TICK_DECIMALS)} min`} />
            {boundaries.map((boundary) => (
              <ReferenceLine key={boundary.step} x={boundary.minutes} stroke="var(--muted)" strokeDasharray="2 4" label={{ value: `S${boundary.step}`, position: "insideTopLeft", fill: "var(--muted)" }} />
            ))}
            <Line dataKey="value" stroke={LINE_COLOR} strokeWidth={2} dot={false} isAnimationActive={false} />
          </LineChart>
        </ResponsiveContainer>
      )}
    </ChartFrame>
  );
}
