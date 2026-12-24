import { languageColor, languageLabel } from "../logic/language";
import type { LanguageSummary } from "../logic/summary";
import { formatInteger, formatMs } from "../logic/units";
import { FlagBadges } from "./Badges";

const NO_VALUE = "—";

function capacityRange(summary: LanguageSummary): string {
  if (summary.minCapacity === null || summary.maxCapacity === null) return NO_VALUE;
  return `${formatInteger(summary.minCapacity)} .. ${formatInteger(summary.maxCapacity)}`;
}

function runCount(summary: LanguageSummary): string {
  if (summary.excludedRuns === 0) return String(summary.includedRuns);
  return `${summary.includedRuns} (+${summary.excludedRuns} excluded)`;
}

function CapacityRow({ summary }: { summary: LanguageSummary }) {
  const { medianCapacity, p99AtCapacityUs } = summary;
  return (
    <tr>
      <th scope="row">
        <span className="swatch" style={{ backgroundColor: languageColor(summary.lang) }} aria-hidden="true" />
        {languageLabel(summary.lang)}
      </th>
      <td className="num">{runCount(summary)}</td>
      <td className="num">{medianCapacity === null ? NO_VALUE : formatInteger(medianCapacity)}</td>
      <td className="num">{capacityRange(summary)}</td>
      <td className="num">{p99AtCapacityUs === null ? NO_VALUE : formatMs(p99AtCapacityUs)}</td>
      <td>
        <FlagBadges flags={summary.flags} />
      </td>
    </tr>
  );
}

export function CapacityTable({ summaries }: { summaries: LanguageSummary[] }) {
  return (
    <div className="table-scroll">
      <table>
        <caption>Capacity by language (median of the compared runs)</caption>
        <thead>
          <tr>
            <th scope="col">Language</th>
            <th scope="col" className="num">Runs</th>
            <th scope="col" className="num">Median capacity (clients)</th>
            <th scope="col" className="num">Min .. max</th>
            <th scope="col" className="num">p99 at capacity (ms)</th>
            <th scope="col">Flags</th>
          </tr>
        </thead>
        <tbody>
          {summaries.map((summary) => (
            <CapacityRow key={summary.lang} summary={summary} />
          ))}
        </tbody>
      </table>
    </div>
  );
}
