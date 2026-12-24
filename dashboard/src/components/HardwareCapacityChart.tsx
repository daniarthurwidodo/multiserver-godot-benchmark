import { Bar, BarChart, CartesianGrid, LabelList, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import type { Run } from "../data/types";
import { useSelectedLanguage } from "../hooks/useSelectedLanguage";
import { useHardwareModel } from "../hooks/useViewModels";
import { COST_VCPU } from "../logic/constants";
import { languageColor, languageLabel } from "../logic/language";
import type { Filters } from "../logic/runs";
import { formatInteger } from "../logic/units";
import { ChartFrame } from "./ChartFrame";

const NO_HARDWARE_DATA_TEXT = "No run with 4 vCPU for this scenario and transport.";

export function HardwareCapacityChart({ runs, filters }: { runs: Run[]; filters: Filters }) {
  const { requestedLang, setRequestedLang } = useSelectedLanguage();
  const model = useHardwareModel(runs, filters, requestedLang);
  if (model.lang === null) return <p className="notice">{NO_HARDWARE_DATA_TEXT}</p>;

  const chosenLang = model.lang;
  const control = (
    <label className="checkbox-label">
      Language
      <select value={chosenLang} onChange={(event) => setRequestedLang(event.target.value)}>
        {model.languages.map((lang) => (
          <option key={lang} value={lang}>
            {languageLabel(lang)}
          </option>
        ))}
      </select>
    </label>
  );
  const description = model.bars.map((bar) => `${bar.label} ${formatInteger(bar.capacity)} clients, ${bar.runCount} runs`).join(", ");

  return (
    <ChartFrame title={`Capacity by hardware (clients, ${COST_VCPU} vCPU)`} description={description} controls={control}>
      <ResponsiveContainer width="100%" height="100%">
        <BarChart data={model.bars} margin={{ top: 20, right: 16, bottom: 4, left: 8 }}>
          <CartesianGrid strokeDasharray="3 3" vertical={false} />
          <XAxis dataKey="label" />
          <YAxis tickFormatter={formatInteger} width={64} />
          <Tooltip formatter={(value: unknown, _name: unknown, item: { payload?: { cpuModel?: string; runCount?: number } }) => [`${formatInteger(Number(value))} clients (${item.payload?.runCount ?? 0} runs) ${item.payload?.cpuModel ?? ""}`, "capacity"]} />
          <Bar dataKey="capacity" fill={languageColor(chosenLang)} isAnimationActive={false}>
            <LabelList dataKey="capacity" position="top" formatter={(value: unknown) => formatInteger(Number(value))} />
          </Bar>
        </BarChart>
      </ResponsiveContainer>
    </ChartFrame>
  );
}
