import type { PricesFile } from "../data/types";
import { languageColor, languageLabel } from "../logic/language";
import type { LanguageCostRow } from "../logic/cost";
import { NOT_AVAILABLE_TEXT } from "../logic/constants";
import { formatInteger, formatMoney } from "../logic/units";

interface PlayerCostTableProps {
  rows: LanguageCostRow[];
  prices: PricesFile;
}

export function PlayerCostTable({ rows, prices }: PlayerCostTableProps) {
  return (
    <div className="table-scroll">
      <table>
        <caption>Cost to host 1,000 players for a month ({prices.currency})</caption>
        <thead>
          <tr>
            <th scope="col">Language</th>
            <th scope="col" className="num">Capacity (clients)</th>
            {prices.providers.map((provider) => (
              <th key={provider.id} scope="col" className="num">{provider.name}</th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => (
            <tr key={row.lang}>
              <th scope="row">
                <span className="swatch" style={{ backgroundColor: languageColor(row.lang) }} aria-hidden="true" />
                {languageLabel(row.lang)}
              </th>
              <td className="num">{row.capacityClients === null ? NOT_AVAILABLE_TEXT : formatInteger(row.capacityClients)}</td>
              {prices.providers.map((provider) => (
                <td key={provider.id} className="num">{formatMoney(row.costs[provider.id], { currency: prices.currency })}</td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
