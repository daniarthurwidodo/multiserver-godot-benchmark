import type { ReactNode } from "react";
import {
  CartesianGrid,
  Legend,
  Line,
  LineChart,
  ReferenceLine,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from "recharts";
import { languageColor, languageLabel } from "../logic/language";
import { CLIENTS_KEY, type CompareRow } from "../logic/series";
import { formatAxisValue, formatInteger } from "../logic/units";
import { ChartFrame } from "./ChartFrame";

interface LanguageLineChartProps {
  title: string;
  unitLabel: string;
  rows: CompareRow[];
  languages: string[];
  limitMs?: number | null;
  isLogScale?: boolean;
  controls?: ReactNode;
}

const TOOLTIP_DECIMALS = 2;
const formatValue = (value: unknown): string => Number(value).toFixed(TOOLTIP_DECIMALS);

export function LanguageLineChart(props: LanguageLineChartProps) {
  const { title, unitLabel, rows, languages, limitMs = null, isLogScale = false, controls } = props;
  const upperBound = (dataMax: number) => Math.max(dataMax, limitMs ?? 0);

  return (
    <ChartFrame title={`${title} (${unitLabel}) vs clients`} description={`One line per language, ${rows.length} client counts.`} controls={controls}>
      <ResponsiveContainer width="100%" height="100%">
        <LineChart data={rows} margin={{ top: 12, right: 24, bottom: 8, left: 8 }}>
          <CartesianGrid strokeDasharray="3 3" />
          <XAxis dataKey={CLIENTS_KEY} type="number" domain={["dataMin", "dataMax"]} tickFormatter={formatInteger} />
          <YAxis
            scale={isLogScale ? "log" : "linear"}
            domain={[isLogScale ? "auto" : 0, upperBound]}
            allowDataOverflow={isLogScale}
            tickFormatter={formatAxisValue}
            width={64}
          />
          <Tooltip formatter={(value: unknown, name: unknown) => [`${formatValue(value)} ${unitLabel}`, languageLabel(String(name))]} labelFormatter={(clients: unknown) => `${formatInteger(Number(clients))} clients`} />
          <Legend formatter={(lang: unknown) => languageLabel(String(lang))} />
          {limitMs !== null && (
            <ReferenceLine y={limitMs} stroke="var(--danger)" strokeDasharray="6 4" label={{ value: `limit ${limitMs.toFixed(TOOLTIP_DECIMALS)} ms`, position: "insideTopLeft", fill: "var(--danger)" }} />
          )}
          {languages.map((lang) => (
            <Line key={lang} dataKey={lang} stroke={languageColor(lang)} strokeWidth={2} dot={{ r: 3 }} connectNulls isAnimationActive={false} />
          ))}
        </LineChart>
      </ResponsiveContainer>
    </ChartFrame>
  );
}
