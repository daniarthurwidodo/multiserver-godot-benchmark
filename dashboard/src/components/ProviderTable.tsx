import type { CloudProvider, PricesFile } from "../data/types";
import { PRICE_NOT_SET_TEXT, UNIT_PRICE_DECIMALS } from "../logic/constants";
import { getMonthlyCost, isSelfHosted, safeHttpUrl } from "../logic/cost";
import { formatMoney } from "../logic/units";
import { PriceStatusBadge } from "./StatusBadge";

interface PriceCellProps {
  amount: number | null;
  suffix: string;
  currency: string;
  decimals?: number;
}

function PriceCell({ amount, suffix, currency, decimals }: PriceCellProps) {
  if (amount === null) return <>{PRICE_NOT_SET_TEXT}</>;
  return <>{formatMoney(amount, { currency, decimals })} / {suffix}</>;
}

function MonthlyCell({ provider, prices }: { provider: CloudProvider; prices: PricesFile }) {
  const monthly = getMonthlyCost(provider, prices.hours_per_month);
  if (monthly.usd !== null) return <PriceCell amount={monthly.usd} suffix="month" currency={prices.currency} />;
  if (isSelfHosted(provider)) return <>n/a, missing {monthly.missingFields.join(", ")}</>;
  return <>{PRICE_NOT_SET_TEXT}</>;
}

function describeInstance(provider: CloudProvider): string {
  const ram = provider.ram_gib === null ? "" : `, ${provider.ram_gib} GiB`;
  return `${provider.instance}, ${provider.vcpu} vCPU${ram}`;
}

export function ProviderTable({ prices }: { prices: PricesFile }) {
  return (
    <div className="table-scroll">
      <table>
        <caption>Providers (one instance with 4 vCPU)</caption>
        <thead>
          <tr>
            <th scope="col">Provider</th>
            <th scope="col">Instance</th>
            <th scope="col">Hardware label</th>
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
                <td>{describeInstance(provider)}</td>
                <td>{provider.host_label ?? "any run"}</td>
                <td className="num"><PriceCell amount={provider.hourly_usd} suffix="hour" currency={prices.currency} decimals={UNIT_PRICE_DECIMALS} /></td>
                <td className="num"><MonthlyCell provider={provider} prices={prices} /></td>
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
