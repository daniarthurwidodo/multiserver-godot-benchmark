import type { PricesFile } from "../data/types";
import type { BenchmarkCostRow } from "../logic/cost";
import { HOURLY_MONEY_DECIMALS } from "../logic/constants";
import { formatMoney } from "../logic/units";

interface BenchmarkCostTableProps {
  rows: BenchmarkCostRow[];
  prices: PricesFile;
}

export function BenchmarkCostTable({ rows, prices }: BenchmarkCostTableProps) {
  const plan = prices.benchmark_plan;
  const money = (amount: number | null, decimals?: number) => formatMoney(amount, { currency: prices.currency, decimals });
  return (
    <div className="table-scroll">
      <table>
        <caption>
          Cost of the benchmark: {plan.machines} machines, each total includes {plan.setup_hours} h of setup ({prices.currency})
        </caption>
        <thead>
          <tr>
            <th scope="col">Provider</th>
            <th scope="col" className="num">Hourly (one machine)</th>
            <th scope="col" className="num">Low ({plan.hours_low} h)</th>
            <th scope="col" className="num">Mid ({plan.hours_mid} h)</th>
            <th scope="col" className="num">High ({plan.hours_high} h)</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => (
            <tr key={row.providerId}>
              <th scope="row">{row.providerName}</th>
              <td className="num">{money(row.hourlyUsd, HOURLY_MONEY_DECIMALS)}</td>
              <td className="num">{money(row.low)}</td>
              <td className="num">{money(row.mid)}</td>
              <td className="num">{money(row.high)}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <p>{plan.note}</p>
    </div>
  );
}
