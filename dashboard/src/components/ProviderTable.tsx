import type { PricesFile } from "../data/types";
import { HOURLY_MONEY_DECIMALS, PRICE_NOT_SET_TEXT } from "../logic/constants";
import { safeHttpUrl } from "../logic/cost";
import { formatMoney } from "../logic/units";
import { PriceStatusBadge } from "./StatusBadge";

interface PriceCellProps {
  amount: number | null;
  suffix: string;
  prices: PricesFile;
  decimals?: number;
}

function PriceCell({ amount, suffix, prices, decimals }: PriceCellProps) {
  if (amount === null) return <>{PRICE_NOT_SET_TEXT}</>;
  return <>{formatMoney(amount, { currency: prices.currency, decimals })} / {suffix}</>;
}

export function ProviderTable({ prices }: { prices: PricesFile }) {
  return (
    <div className="table-scroll">
      <table>
        <caption>Providers (one instance with 4 vCPU and 8 GiB)</caption>
        <thead>
          <tr>
            <th scope="col">Provider</th>
            <th scope="col">Instance</th>
            <th scope="col" className="num">Hourly</th>
            <th scope="col" className="num">Monthly ({prices.hours_per_month} h)</th>
            <th scope="col">Status</th>
            <th scope="col">Note</th>
            <th scope="col">Source</th>
          </tr>
        </thead>
        <tbody>
          {prices.providers.map((provider) => {
            const sourceUrl = safeHttpUrl(provider.source_url);
            return (
              <tr key={provider.id}>
                <th scope="row">{provider.name}</th>
                <td>{provider.instance}, {provider.vcpu} vCPU, {provider.ram_gib} GiB</td>
                <td className="num"><PriceCell amount={provider.hourly_usd} suffix="hour" prices={prices} decimals={HOURLY_MONEY_DECIMALS} /></td>
                <td className="num"><PriceCell amount={provider.monthly_usd} suffix="month" prices={prices} /></td>
                <td><PriceStatusBadge status={provider.status} /></td>
                <td>{provider.note}</td>
                <td>{sourceUrl ? <a href={sourceUrl} target="_blank" rel="noreferrer">source</a> : "no link"}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}
