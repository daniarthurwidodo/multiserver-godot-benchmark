import { Bar, BarChart, CartesianGrid, Cell, LabelList, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import { NOT_AVAILABLE_TEXT } from "../logic/constants";
import { languageColor, languageLabel } from "../logic/language";
import type { MemoryBar } from "../logic/memory";
import { formatAxisValue } from "../logic/units";
import { ChartFrame } from "./ChartFrame";
import type { ReactNode } from "react";

interface MemoryBarChartProps {
  title: string;
  unitLabel: string;
  bars: MemoryBar[];
  isLogScale: boolean;
  controls: ReactNode;
}

const LOG_DOMAIN_PADDING = 2;
const LABEL_DECIMALS = 1;

// A language without data gets no bar and the label "n/a": unknown is not zero.
const toCategoryLabel = (bar: MemoryBar): string =>
  bar.value === null ? `${languageLabel(bar.lang)} (${NOT_AVAILABLE_TEXT})` : languageLabel(bar.lang);

export function MemoryBarChart({ title, unitLabel, bars, isLogScale, controls }: MemoryBarChartProps) {
  const data = bars.map((bar) => ({ ...bar, label: toCategoryLabel(bar), value: bar.value ?? undefined }));
  const description = data.map((item) => `${item.label} ${item.value === undefined ? "" : item.value.toFixed(LABEL_DECIMALS)}`).join(", ");

  return (
    <ChartFrame title={`${title} (${unitLabel})`} description={description} controls={controls}>
      <ResponsiveContainer width="100%" height="100%">
        <BarChart data={data} margin={{ top: 20, right: 16, bottom: 4, left: 8 }}>
          <CartesianGrid strokeDasharray="3 3" vertical={false} />
          <XAxis dataKey="label" />
          <YAxis
            scale={isLogScale ? "log" : "linear"}
            domain={isLogScale ? [(dataMin: number) => dataMin / LOG_DOMAIN_PADDING, "auto"] : [0, "auto"]}
            allowDataOverflow={isLogScale}
            tickFormatter={formatAxisValue}
            width={64}
          />
          <Tooltip formatter={(value: unknown) => [`${Number(value).toFixed(LABEL_DECIMALS)} ${unitLabel}`, title]} />
          <Bar dataKey="value" isAnimationActive={false}>
            {data.map((item) => (
              <Cell key={item.lang} fill={languageColor(item.lang)} />
            ))}
            <LabelList dataKey="value" position="top" formatter={(value: unknown) => Number(value).toFixed(LABEL_DECIMALS)} />
          </Bar>
        </BarChart>
      </ResponsiveContainer>
    </ChartFrame>
  );
}
