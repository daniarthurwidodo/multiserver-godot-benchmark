import { Bar, BarChart, CartesianGrid, Legend, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import type { PricesFile } from "../data/types";
import { providerColor } from "../logic/cost";
import type { LanguageCostRow } from "../logic/cost";
import { languageLabel } from "../logic/language";
import { formatAxisValue, formatMoney } from "../logic/units";
import { ChartFrame } from "./ChartFrame";

interface PlayerCostChartProps {
  rows: LanguageCostRow[];
  prices: PricesFile;
}

export function PlayerCostChart({ rows, prices }: PlayerCostChartProps) {
  const options = { currency: prices.currency };
  // A missing cost stays undefined: no bar, never a bar of 0.
  const data = rows.map((row) => ({ label: languageLabel(row.lang), ...Object.fromEntries(Object.entries(row.costs).map(([id, cost]) => [id, cost ?? undefined])) }));
  const description = rows
    .map((row) => `${languageLabel(row.lang)}: ${prices.providers.map((p) => `${p.name} ${formatMoney(row.costs[p.id], options)}`).join(", ")}`)
    .join("; ");

  return (
    <ChartFrame title={`Cost to host 1,000 players for a month (${prices.currency})`} description={description}>
      <ResponsiveContainer width="100%" height="100%">
        <BarChart data={data} margin={{ top: 12, right: 16, bottom: 4, left: 8 }}>
          <CartesianGrid strokeDasharray="3 3" vertical={false} />
          <XAxis dataKey="label" />
          <YAxis tickFormatter={formatAxisValue} width={64} />
          <Tooltip formatter={(value: unknown, name: unknown) => [formatMoney(Number(value), options), String(name)]} />
          <Legend />
          {prices.providers.map((provider) => (
            <Bar key={provider.id} dataKey={provider.id} name={provider.name} fill={providerColor(provider.id)} isAnimationActive={false} />
          ))}
        </BarChart>
      </ResponsiveContainer>
    </ChartFrame>
  );
}
