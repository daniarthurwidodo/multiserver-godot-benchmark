import type { PricesFile } from "../data/types";
import { APPLICATION_BYTES_LABEL, NOT_AVAILABLE_TEXT } from "../logic/constants";
import { describeFeasibility, isSelfHosted, type CostBreakdown, type LanguageCostRow } from "../logic/cost";
import { languageColor, languageLabel } from "../logic/language";
import { formatInteger, formatMoney } from "../logic/units";

const GIB_DECIMALS = 1;
const FLAT_PLAN_TEXT = "flat plan";

interface PlayerCostTableProps {
  rows: LanguageCostRow[];
  prices: PricesFile;
}

function HardwareCell({ cost }: { cost: CostBreakdown }) {
  if (cost.run === null) return <>{NOT_AVAILABLE_TEXT}</>;
  return (
    <>
      {cost.run.hostLabel || "unlabelled"}
      {cost.run.cpuModel && <small className="cell-reason">{cost.run.cpuModel}</small>}
    </>
  );
}

function BandwidthCell({ cost, selfHosted }: { cost: CostBreakdown; selfHosted: boolean }) {
  if (cost.egressGib === null) return <>{NOT_AVAILABLE_TEXT}</>;
  const feasibility = cost.feasibility ? describeFeasibility(cost.feasibility) : null;
  return (
    <>
      {cost.egressGib.toFixed(GIB_DECIMALS)} GiB / month
      {cost.isApplicationOnly && <small className="cell-reason">{APPLICATION_BYTES_LABEL}</small>}
      {selfHosted && feasibility && (
        <small className="cell-reason">
          <span aria-hidden="true">{feasibility.icon} </span>
          {feasibility.text}
        </small>
      )}
    </>
  );
}

export function PlayerCostTable({ rows, prices }: PlayerCostTableProps) {
  const options = { currency: prices.currency };
  return (
    <div className="table-scroll">
      <table>
        <caption>Cost to host 1,000 players for a month ({prices.currency})</caption>
        <thead>
          <tr>
            <th scope="col">Language</th>
            <th scope="col">Provider</th>
            <th scope="col" className="num">Capacity (clients)</th>
            <th scope="col">Run hardware</th>
            <th scope="col" className="num">Server</th>
            <th scope="col">Bandwidth sent</th>
            <th scope="col" className="num">Bandwidth cost</th>
            <th scope="col" className="num">Total</th>
          </tr>
        </thead>
        <tbody>
          {rows.flatMap((row) =>
            prices.providers.map((provider) => {
              const cost = row.costs[provider.id];
              const selfHosted = isSelfHosted(provider);
              return (
                <tr key={`${row.lang}-${provider.id}`}>
                  <th scope="row">
                    <span className="swatch" style={{ backgroundColor: languageColor(row.lang) }} aria-hidden="true" />
                    {languageLabel(row.lang)}
                  </th>
                  <td>{provider.name}</td>
                  <td className="num">{cost.run ? formatInteger(cost.run.capacityClients) : NOT_AVAILABLE_TEXT}</td>
                  <td><HardwareCell cost={cost} /></td>
                  <td className="num">{formatMoney(cost.instanceUsd, options)}</td>
                  <td><BandwidthCell cost={cost} selfHosted={selfHosted} /></td>
                  <td className="num">{selfHosted ? FLAT_PLAN_TEXT : formatMoney(cost.egressUsd, options)}</td>
                  <td className="num">
                    {formatMoney(cost.totalUsd, options)}
                    {cost.totalUsd === null && cost.reason && <small className="cell-reason">{cost.reason}</small>}
                  </td>
                </tr>
              );
            }),
          )}
        </tbody>
      </table>
    </div>
  );
}
