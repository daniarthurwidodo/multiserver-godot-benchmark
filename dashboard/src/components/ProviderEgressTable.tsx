import type { CloudProvider, PricesFile } from "../data/types";
import { NOT_AVAILABLE_TEXT, UNIT_PRICE_DECIMALS } from "../logic/constants";
import { isSelfHosted, safeHttpUrl } from "../logic/cost";
import { formatInteger, formatMoney } from "../logic/units";
import { PriceStatusBadge } from "./StatusBadge";

function EgressCells({ provider, currency }: { provider: CloudProvider; currency: string }) {
  const { egress } = provider;
  if (isSelfHosted(provider)) {
    const upload = provider.upload_mbit ? `${provider.upload_mbit} Mbit/s upload` : "upload speed unknown";
    return <td colSpan={5}>Flat internet plan, no price per GiB. {upload}. {provider.note}</td>;
  }
  if (!egress) return <td colSpan={5}>{NOT_AVAILABLE_TEXT}</td>;
  const sourceUrl = safeHttpUrl(egress.source_url);
  return (
    <>
      <td className="num">{formatInteger(egress.included_gib)}</td>
      <td className="num">{formatMoney(egress.usd_per_gib, { currency, decimals: UNIT_PRICE_DECIMALS })}</td>
      <td><PriceStatusBadge status={egress.status} /></td>
      <td>{egress.note}</td>
      <td>{sourceUrl ? <a href={sourceUrl} target="_blank" rel="noreferrer">source</a> : "no link"}</td>
    </>
  );
}

export function ProviderEgressTable({ prices }: { prices: PricesFile }) {
  return (
    <div className="table-scroll">
      <table>
        <caption>Bandwidth prices (data that the server sends to the internet; inbound is free; GB means GiB)</caption>
        <thead>
          <tr>
            <th scope="col">Provider</th>
            <th scope="col" className="num">Included (GiB / month)</th>
            <th scope="col" className="num">Price per GiB</th>
            <th scope="col">Status</th>
            <th scope="col">Note</th>
            <th scope="col">Source</th>
          </tr>
        </thead>
        <tbody>
          {prices.providers.map((provider) => (
            <tr key={provider.id}>
              <th scope="row">{provider.name}</th>
              <EgressCells provider={provider} currency={prices.currency} />
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
