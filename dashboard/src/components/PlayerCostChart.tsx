import { Bar, BarChart, CartesianGrid, Legend, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import type { PricesFile } from "../data/types";
import { providerColor, type LanguageCostRow } from "../logic/cost";
import { languageLabel } from "../logic/language";
import { formatAxisValue, formatMoney } from "../logic/units";
import { ChartFrame } from "./ChartFrame";

interface PlayerCostChartProps {
  rows: LanguageCostRow[];
  prices: PricesFile;
}

const BANDWIDTH_OPACITY = 0.45;
const serverKey = (providerId: string): string => `${providerId}-server`;
const bandwidthKey = (providerId: string): string => `${providerId}-bandwidth`;

export function PlayerCostChart({ rows, prices }: PlayerCostChartProps) {
  const options = { currency: prices.currency };
  // A missing part stays undefined: no bar, never a bar of 0.
  const data = rows.map((row) => {
    const entry: Record<string, string | number | undefined> = { label: languageLabel(row.lang) };
    for (const provider of prices.providers) {
      entry[serverKey(provider.id)] = row.costs[provider.id].instanceUsd ?? undefined;
      entry[bandwidthKey(provider.id)] = row.costs[provider.id].egressUsd ?? undefined;
    }
    return entry;
  });
  const description = rows
    .map((row) => `${languageLabel(row.lang)}: ${prices.providers.map((p) => `${p.name} total ${formatMoney(row.costs[p.id].totalUsd, options)}`).join(", ")}`)
    .join("; ");

  return (
    <ChartFrame title={`Cost to host 1,000 players for a month (${prices.currency}), server and bandwidth`} description={description}>
      <ResponsiveContainer width="100%" height="100%">
        <BarChart data={data} margin={{ top: 12, right: 16, bottom: 4, left: 8 }}>
          <CartesianGrid strokeDasharray="3 3" vertical={false} />
          <XAxis dataKey="label" />
          <YAxis tickFormatter={formatAxisValue} width={64} />
          <Tooltip formatter={(value: unknown, name: unknown) => [formatMoney(Number(value), options), String(name)]} />
          <Legend />
          {prices.providers.flatMap((provider) => [
            <Bar key={serverKey(provider.id)} dataKey={serverKey(provider.id)} stackId={provider.id} name={`${provider.name} server`} fill={providerColor(provider.id)} isAnimationActive={false} />,
            <Bar key={bandwidthKey(provider.id)} dataKey={bandwidthKey(provider.id)} stackId={provider.id} name={`${provider.name} bandwidth`} fill={providerColor(provider.id)} fillOpacity={BANDWIDTH_OPACITY} isAnimationActive={false} />,
          ])}
        </BarChart>
      </ResponsiveContainer>
    </ChartFrame>
  );
}
