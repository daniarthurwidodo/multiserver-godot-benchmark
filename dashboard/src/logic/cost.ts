import type { CloudProvider, EgressPrice, PricesFile, Run } from "../data/types";
import {
  BITS_PER_BYTE,
  BITS_PER_MBIT,
  BYTES_PER_GIB,
  MBIT_DECIMALS,
  RATIO_DECIMALS,
  COST_PLAYERS_UNIT,
  COST_SCENARIO,
  COST_TRANSPORT,
  COST_VCPU,
  FALLBACK_PROVIDER_COLOR,
  NO_COST_RUN_TEXT,
  NO_HARDWARE_RUN_TEXT,
  PROVIDER_COLORS,
  SECONDS_PER_HOUR,
  WIRE_HEADER_BYTES,
} from "./constants";
import { findCapacityStep, isComparable } from "./runs";
import { orderLanguages } from "./series";
import { formatMoney, isKnownBytes } from "./units";

export const providerColor = (providerId: string): string => PROVIDER_COLORS[providerId] ?? FALLBACK_PROVIDER_COLOR;

const HTTP_URL_PATTERN = /^https?:\/\//i;

// The price file is edited by hand, so only http and https links become links.
export const safeHttpUrl = (url: string): string | null => (HTTP_URL_PATTERN.test(url) ? url : null);

export const isSelfHosted = (provider: CloudProvider): boolean => provider.kind === "self-hosted";

const hostLabelOf = (run: Run): string => run.host_label ?? "";

const isCostRun = (run: Run): boolean =>
  run.scenario === COST_SCENARIO && run.transport === COST_TRANSPORT && run.vcpu === COST_VCPU && isComparable(run);

// The run with the best valid capacity of the cost scenario (4 vCPU, UDP echo). Null when there is none.
// With a host label, only runs of that hardware count. The capacity and the traffic come from this one run.
export function getCostRun(runs: Run[], lang: string, hostLabel?: string): Run | null {
  const candidates = runs.filter(
    (run) =>
      run.lang === lang &&
      isCostRun(run) &&
      run.capacity_clients > 0 &&
      (hostLabel === undefined || hostLabelOf(run) === hostLabel),
  );
  return candidates.reduce<Run | null>((best, run) => (best === null || run.capacity_clients > best.capacity_clients ? run : best), null);
}

export interface WireTraffic {
  bytesPerClientPerSec: number;
  // True when the packet rate is unknown: the value is then a lower bound.
  isApplicationOnly: boolean;
}

// Bytes that the provider bills for one client each second: application bytes plus the packet headers.
export function getWireTraffic(run: Run): WireTraffic | null {
  const step = findCapacityStep(run);
  const applicationBytes = step?.server_bytes_out_per_client_per_sec;
  if (!isKnownBytes(applicationBytes)) return null;
  const packets = step?.server_packets_out_per_client_per_sec;
  if (!isKnownBytes(packets)) return { bytesPerClientPerSec: applicationBytes, isApplicationOnly: true };
  return { bytesPerClientPerSec: applicationBytes + packets * WIRE_HEADER_BYTES[run.transport], isApplicationOnly: false };
}

export interface MonthlyCost {
  usd: number | null;
  missingFields: string[];
}

const SELF_HOSTED_FIELDS = ["hardware_usd", "lifetime_months", "power_watts", "electricity_usd_per_kwh", "internet_monthly_usd"] as const;

// Cloud: the monthly price. Self-hosted: hardware / lifetime + power + internet.
export function getMonthlyCost(provider: CloudProvider, hoursPerMonth: number): MonthlyCost {
  if (!isSelfHosted(provider)) {
    return provider.monthly_usd === null ? { usd: null, missingFields: ["monthly_usd"] } : { usd: provider.monthly_usd, missingFields: [] };
  }
  const missingFields = SELF_HOSTED_FIELDS.filter((field) => provider[field] === null || provider[field] === undefined);
  const lifetime = provider.lifetime_months;
  if (missingFields.length > 0 || !lifetime || lifetime <= 0) return { usd: null, missingFields: missingFields.length > 0 ? [...missingFields] : ["lifetime_months"] };
  const power = ((provider.power_watts ?? 0) / 1000) * hoursPerMonth * (provider.electricity_usd_per_kwh ?? 0);
  return { usd: (provider.hardware_usd ?? 0) / lifetime + power + (provider.internet_monthly_usd ?? 0), missingFields: [] };
}

interface EgressVolumeOptions {
  bytesOutPerClientPerSec: number;
  players: number;
  hoursPerMonth: number;
}

// Data that the server sends in one month, in GiB (1024^3 bytes).
export function egressGibPerMonth({ bytesOutPerClientPerSec, players, hoursPerMonth }: EgressVolumeOptions): number {
  return (bytesOutPerClientPerSec * players * hoursPerMonth * SECONDS_PER_HOUR) / BYTES_PER_GIB;
}

export const egressCostUsd = (gib: number, egress: EgressPrice): number =>
  Math.max(0, gib - egress.included_gib) * egress.usd_per_gib;

export interface UploadFeasibility {
  neededMbit: number;
  availableMbit: number | null;
  ratio: number | null;
  // Null when the upload speed is unknown.
  isEnough: boolean | null;
}

export function computeUploadFeasibility(bytesOutPerClientPerSec: number, availableMbit: number | null): UploadFeasibility {
  const neededMbit = (bytesOutPerClientPerSec * COST_PLAYERS_UNIT * BITS_PER_BYTE) / BITS_PER_MBIT;
  if (availableMbit === null || availableMbit <= 0) return { neededMbit, availableMbit: null, ratio: null, isEnough: null };
  return { neededMbit, availableMbit, ratio: availableMbit / neededMbit, isEnough: availableMbit >= neededMbit };
}

export function describeFeasibility(feasibility: UploadFeasibility): { icon: string; text: string } {
  const needed = `${feasibility.neededMbit.toFixed(MBIT_DECIMALS)} Mbit/s`;
  if (feasibility.isEnough === null || feasibility.ratio === null || feasibility.availableMbit === null) {
    return { icon: "?", text: `needs ${needed}, upload speed unknown` };
  }
  const detail = `needs ${needed} of ${feasibility.availableMbit} Mbit/s (${feasibility.ratio.toFixed(RATIO_DECIMALS)}x)`;
  return feasibility.isEnough ? { icon: "✔", text: `enough: ${detail}` } : { icon: "✖", text: `not enough: ${detail}` };
}

export interface CostRunInfo {
  runName: string;
  hostLabel: string;
  cpuModel: string;
  capacityClients: number;
}

// Every money part is null when unknown: n/a, never 0.
export interface CostBreakdown {
  run: CostRunInfo | null;
  instanceUsd: number | null;
  egressGib: number | null;
  egressUsd: number | null;
  totalUsd: number | null;
  isApplicationOnly: boolean;
  feasibility: UploadFeasibility | null;
  // Why the total is n/a. Null when the total is known.
  reason: string | null;
}

function toRunInfo(run: Run): CostRunInfo {
  return { runName: run.run_name, hostLabel: hostLabelOf(run), cpuModel: run.cpu_model ?? "", capacityClients: run.capacity_clients };
}

function missingReason(provider: CloudProvider, monthly: MonthlyCost): string {
  return monthly.missingFields.length > 0 ? `missing ${monthly.missingFields.join(", ")}` : `price not set for ${provider.name}`;
}

function pickReason(provider: CloudProvider, parts: { hasRun: boolean; monthly: MonthlyCost; hasTotal: boolean; hasTraffic: boolean }): string | null {
  if (!parts.hasRun) return provider.host_label !== undefined ? NO_HARDWARE_RUN_TEXT : NO_COST_RUN_TEXT;
  if (provider.vcpu !== COST_VCPU) return `provider is not ${COST_VCPU} vCPU`;
  if (parts.monthly.usd === null) return missingReason(provider, parts.monthly);
  if (parts.hasTotal) return null;
  return parts.hasTraffic ? "bandwidth price not set" : "traffic not measured";
}

export function computeCostBreakdown(provider: CloudProvider, run: Run | null, hoursPerMonth: number): CostBreakdown {
  const monthly = getMonthlyCost(provider, hoursPerMonth);
  const traffic = run ? getWireTraffic(run) : null;
  const capacity = run ? run.capacity_clients : 0;
  const canPrice = run !== null && capacity > 0 && provider.vcpu === COST_VCPU && monthly.usd !== null;
  const instanceUsd = canPrice && monthly.usd !== null ? monthly.usd / (capacity / COST_PLAYERS_UNIT) : null;
  const egressGib = traffic ? egressGibPerMonth({ bytesOutPerClientPerSec: traffic.bytesPerClientPerSec, players: COST_PLAYERS_UNIT, hoursPerMonth }) : null;
  const selfHosted = isSelfHosted(provider);
  const egressUsd = selfHosted || egressGib === null || !provider.egress ? null : egressCostUsd(egressGib, provider.egress);
  const totalUsd = instanceUsd === null ? null : selfHosted ? instanceUsd : egressUsd === null ? null : instanceUsd + egressUsd;
  return {
    run: run ? toRunInfo(run) : null,
    instanceUsd,
    egressGib,
    egressUsd,
    totalUsd,
    isApplicationOnly: traffic?.isApplicationOnly ?? false,
    feasibility: selfHosted && traffic ? computeUploadFeasibility(traffic.bytesPerClientPerSec, provider.upload_mbit ?? null) : null,
    reason: pickReason(provider, { hasRun: run !== null, monthly, hasTotal: totalUsd !== null, hasTraffic: traffic !== null }),
  };
}

export interface LanguageCostRow {
  lang: string;
  // Breakdown for each provider id.
  costs: Record<string, CostBreakdown>;
}

export function buildLanguageCostRows(runs: Run[], prices: PricesFile): LanguageCostRow[] {
  return orderLanguages(runs.map((run) => run.lang)).map((lang) => {
    const costs = Object.fromEntries(
      prices.providers.map((provider) => [
        provider.id,
        computeCostBreakdown(provider, getCostRun(runs, lang, provider.host_label), prices.hours_per_month),
      ]),
    );
    return { lang, costs };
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

function describeProviderCost(provider: CloudProvider, cost: CostBreakdown, currency: string): string {
  const options = { currency };
  const server = formatMoney(cost.instanceUsd, options);
  if (isSelfHosted(provider)) return `${server} on ${provider.name} (flat internet plan)`;
  if (cost.totalUsd === null) return `${server} on ${provider.name} (server only, bandwidth n/a)`;
  return `${formatMoney(cost.totalUsd, options)} on ${provider.name} (server ${server}, bandwidth ${formatMoney(cost.egressUsd, options)})`;
}

// Text for the run page. A provider with a host label counts only for runs of that hardware.
// Null when the run has no 4 vCPU capacity or no provider has a price.
export function buildRunCostText(run: Run, prices: PricesFile): string | null {
  if (run.vcpu !== COST_VCPU || run.capacity_clients <= 0) return null;
  const parts = prices.providers
    .filter((provider) => provider.host_label === undefined || provider.host_label === hostLabelOf(run))
    .map((provider) => ({ provider, cost: computeCostBreakdown(provider, run, prices.hours_per_month) }))
    .filter(({ cost }) => cost.instanceUsd !== null)
    .map(({ provider, cost }) => describeProviderCost(provider, cost, prices.currency));
  if (parts.length === 0) return null;
  const withMonth = parts[0].replace(" on ", " per month on ");
  return `Cost per ${COST_PLAYERS_UNIT.toLocaleString("en-US")} players: ${[withMonth, ...parts.slice(1)].join(", ")}.`;
}
