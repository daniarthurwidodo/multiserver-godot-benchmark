import type { CloudProvider, PricesFile, Run } from "../data/types";
import {
  COST_PLAYERS_UNIT,
  COST_SCENARIO,
  COST_TRANSPORT,
  COST_VCPU,
  FALLBACK_PROVIDER_COLOR,
  PROVIDER_COLORS,
} from "./constants";
import { isComparable } from "./runs";
import { orderLanguages } from "./series";
import { formatMoney } from "./units";

export const providerColor = (providerId: string): string => PROVIDER_COLORS[providerId] ?? FALLBACK_PROVIDER_COLOR;

const HTTP_URL_PATTERN = /^https?:\/\//i;

// The price file is edited by hand, so only http and https links become links.
export const safeHttpUrl = (url: string): string | null => (HTTP_URL_PATTERN.test(url) ? url : null);

const isCostRun = (run: Run): boolean =>
  run.scenario === COST_SCENARIO && run.transport === COST_TRANSPORT && run.vcpu === COST_VCPU && isComparable(run);

// Best valid capacity of the cost scenario (4 vCPU, UDP echo). Null when there is none.
export function getCostCapacity(runs: Run[], lang: string): number | null {
  const capacities = runs.filter((run) => run.lang === lang && isCostRun(run)).map((run) => run.capacity_clients);
  const best = Math.max(0, ...capacities);
  return best > 0 ? best : null;
}

// Monthly price of one instance, shared by the players that one instance holds, for 1,000 players.
export function costPerThousandPlayers(provider: CloudProvider, capacityClients: number | null): number | null {
  if (provider.monthly_usd === null || provider.vcpu !== COST_VCPU) return null;
  if (capacityClients === null || capacityClients <= 0) return null;
  return provider.monthly_usd / (capacityClients / COST_PLAYERS_UNIT);
}

export interface LanguageCostRow {
  lang: string;
  capacityClients: number | null;
  // Cost for each provider id. Null means n/a.
  costs: Record<string, number | null>;
}

export function buildLanguageCostRows(runs: Run[], providers: CloudProvider[]): LanguageCostRow[] {
  return orderLanguages(runs.map((run) => run.lang)).map((lang) => {
    const capacityClients = getCostCapacity(runs, lang);
    const costs = Object.fromEntries(
      providers.map((provider) => [provider.id, costPerThousandPlayers(provider, capacityClients)]),
    );
    return { lang, capacityClients, costs };
  });
}

export interface BenchmarkCostRow {
  providerId: string;
  providerName: string;
  hourlyUsd: number | null;
  setupHours: number;
  low: number | null;
  mid: number | null;
  high: number | null;
}

const hoursCost = (provider: CloudProvider, machines: number, hours: number): number | null =>
  provider.hourly_usd === null ? null : machines * provider.hourly_usd * hours;

// Each total is machines x hourly price x (run hours + setup hours).
export function buildBenchmarkCostRows(prices: PricesFile): BenchmarkCostRow[] {
  const { machines, hours_low, hours_mid, hours_high, setup_hours } = prices.benchmark_plan;
  return prices.providers.map((provider) => ({
    providerId: provider.id,
    providerName: provider.name,
    hourlyUsd: provider.hourly_usd,
    setupHours: setup_hours,
    low: hoursCost(provider, machines, hours_low + setup_hours),
    mid: hoursCost(provider, machines, hours_mid + setup_hours),
    high: hoursCost(provider, machines, hours_high + setup_hours),
  }));
}

// Text for the run page. Null when the run has no 4 vCPU capacity or no provider has a price.
export function buildRunCostText(run: Run, prices: PricesFile): string | null {
  if (run.vcpu !== COST_VCPU || run.capacity_clients <= 0) return null;
  const options = { currency: prices.currency };
  const parts = prices.providers
    .map((provider) => ({ provider, cost: costPerThousandPlayers(provider, run.capacity_clients) }))
    .filter((entry) => entry.cost !== null)
    .map(({ provider, cost }, index) => `${formatMoney(cost, options)}${index === 0 ? " per month" : ""} on ${provider.name}`);
  return parts.length === 0 ? null : `Cost per ${COST_PLAYERS_UNIT.toLocaleString("en-US")} players: ${parts.join(", ")}.`;
}
