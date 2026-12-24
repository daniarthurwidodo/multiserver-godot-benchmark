import { Bar, BarChart, CartesianGrid, Cell, LabelList, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import { languageColor, languageLabel } from "../logic/language";
import { formatInteger } from "../logic/units";
import type { LanguageSummary } from "../logic/summary";
import { ChartFrame } from "./ChartFrame";

export function CapacityBarChart({ summaries }: { summaries: LanguageSummary[] }) {
  const bars = summaries
    .filter((summary) => summary.medianCapacity !== null)
    .map((summary) => ({ lang: summary.lang, label: languageLabel(summary.lang), capacity: summary.medianCapacity }));

  if (bars.length === 0) return null;
  const description = bars.map((bar) => `${bar.label} ${formatInteger(bar.capacity ?? 0)}`).join(", ");

  return (
    <ChartFrame title="Median capacity (clients)" description={description}>
      <ResponsiveContainer width="100%" height="100%">
        <BarChart data={bars} margin={{ top: 20, right: 16, bottom: 4, left: 8 }}>
          <CartesianGrid strokeDasharray="3 3" vertical={false} />
          <XAxis dataKey="label" />
          <YAxis tickFormatter={formatInteger} width={64} />
          <Tooltip formatter={(value: unknown) => [formatInteger(Number(value)), "clients"]} />
          <Bar dataKey="capacity" isAnimationActive={false}>
            {bars.map((bar) => (
              <Cell key={bar.lang} fill={languageColor(bar.lang)} />
            ))}
            <LabelList dataKey="capacity" position="top" formatter={(value: unknown) => formatInteger(Number(value))} />
          </Bar>
        </BarChart>
      </ResponsiveContainer>
    </ChartFrame>
  );
}
