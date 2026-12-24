import { describe, expect, it } from "vitest";
import type { CloudProvider, PricesFile } from "../data/types";
import { validatePricesFile } from "../data/validate";
import { buildBenchmarkCostRows, buildLanguageCostRows, buildRunCostText, costPerThousandPlayers, getCostCapacity, safeHttpUrl } from "./cost";
import { parseHash } from "./route";
import { makeRun } from "./testFixtures";
import { formatMoney } from "./units";

function makeProvider(overrides: Partial<CloudProvider> = {}): CloudProvider {
  return {
    id: "aws", name: "AWS", instance: "c7i.xlarge", vcpu: 4, ram_gib: 8, hourly_usd: 0.2, monthly_usd: 100,
    status: "third-party", source_url: "https://example.com", note: "", ...overrides,
  };
}

const makePrices = (providers: CloudProvider[]): PricesFile => ({
  updated_at: "2026-12-24", currency: "USD", hours_per_month: 730, providers,
  benchmark_plan: { machines: 2, hours_low: 100, hours_mid: 200, hours_high: 300, setup_hours: 10, note: "" },
});

const run4 = (overrides = {}) => makeRun({ vcpu: 4, capacity_clients: 5000, ...overrides });

describe("getCostCapacity", () => {
  it("takes the best valid 4 vCPU UDP echo capacity", () => {
    const runs = [run4({ capacity_clients: 4000 }), run4({ capacity_clients: 6000 }), run4({ capacity_clients: 9000, valid: false })];
    expect(getCostCapacity(runs, "go")).toBe(6000);
  });
  it("ignores other scenarios, CPU sizes, transports, development runs and other languages", () => {
    const runs = [
      run4({ scenario: "room" }), run4({ vcpu: 1 }), run4({ transport: "ws" }),
      run4({ host: { os: "darwin", arch: "arm64", cpu_count: 10 } }), run4({ lang: "rust" }), run4({ dirty: true }),
    ];
    expect(getCostCapacity(runs, "go")).toBeNull();
  });
  it("returns null, not 0, for capacity 0", () => {
    expect(getCostCapacity([run4({ capacity_clients: 0 })], "go")).toBeNull();
  });
});

describe("costPerThousandPlayers", () => {
  it("divides the monthly price by the thousands of players of one instance", () => {
    expect(costPerThousandPlayers(makeProvider({ monthly_usd: 100 }), 5000)).toBe(20);
    expect(costPerThousandPlayers(makeProvider({ monthly_usd: 100 }), 500)).toBe(200);
  });
  it("is null for no price, no capacity or a provider that is not 4 vCPU", () => {
    expect(costPerThousandPlayers(makeProvider({ monthly_usd: null }), 5000)).toBeNull();
    expect(costPerThousandPlayers(makeProvider(), null)).toBeNull();
    expect(costPerThousandPlayers(makeProvider(), 0)).toBeNull();
    expect(costPerThousandPlayers(makeProvider({ vcpu: 2 }), 5000)).toBeNull();
  });
});

describe("buildLanguageCostRows", () => {
  it("shows n/a (null) for a language without capacity and a provider without price", () => {
    const providers = [makeProvider(), makeProvider({ id: "tencent", monthly_usd: null })];
    const rows = buildLanguageCostRows([run4(), run4({ lang: "rust", capacity_clients: 0 })], providers);
    expect(rows[0].costs).toEqual({ aws: 20, tencent: null });
    expect(rows[1]).toMatchObject({ lang: "rust", capacityClients: null, costs: { aws: null, tencent: null } });
  });
});

describe("buildBenchmarkCostRows", () => {
  it("is machines x hourly x (hours + setup), and null without a price", () => {
    const [priced, unpriced] = buildBenchmarkCostRows(makePrices([makeProvider(), makeProvider({ hourly_usd: null })]));
    expect(priced.low).toBeCloseTo(2 * 0.2 * 110);
    expect(priced.high).toBeCloseTo(2 * 0.2 * 310);
    expect(unpriced).toMatchObject({ low: null, mid: null, high: null });
  });
});

describe("buildRunCostText", () => {
  const prices = makePrices([makeProvider(), makeProvider({ id: "do", name: "DigitalOcean", monthly_usd: 50 }), makeProvider({ id: "t", name: "Tencent", monthly_usd: null })]);
  it("lists the priced providers", () => {
    expect(buildRunCostText(run4(), prices)).toBe("Cost per 1,000 players: $20.00 per month on AWS, $10.00 on DigitalOcean.");
  });
  it("is null without a 4 vCPU capacity or without any price", () => {
    expect(buildRunCostText(makeRun({ vcpu: 1 }), prices)).toBeNull();
    expect(buildRunCostText(run4({ capacity_clients: 0 }), prices)).toBeNull();
    expect(buildRunCostText(run4(), makePrices([makeProvider({ monthly_usd: null })]))).toBeNull();
  });
});

describe("helpers", () => {
  it("formats money and never shows null as 0", () => {
    expect(formatMoney(130.31, { currency: "USD" })).toBe("$130.31");
    expect(formatMoney(0.1785, { currency: "USD", decimals: 4 })).toBe("$0.1785");
    expect(formatMoney(null, { currency: "USD" })).toBe("n/a");
  });
  it("allows only http and https links", () => {
    expect(safeHttpUrl("https://a.example")).toBe("https://a.example");
    expect(safeHttpUrl("javascript:alert(1)")).toBeNull();
  });
  it("routes #/cost", () => {
    expect(parseHash("#/cost")).toEqual({ name: "cost" });
  });
});

describe("validatePricesFile", () => {
  it("accepts null prices and names a bad field", () => {
    const good = makePrices([makeProvider({ hourly_usd: null, monthly_usd: null, status: "unknown" })]);
    expect(validatePricesFile(good).providers).toHaveLength(1);
    const bad = makePrices([makeProvider({ status: "guess" as never })]);
    expect(() => validatePricesFile(bad)).toThrow(/prices\.json: providers\[0\]\.status must be one of/);
    expect(() => validatePricesFile({ ...good, hours_per_month: "730" })).toThrow(/hours_per_month must be a finite number/);
  });
});
