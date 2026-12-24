import { describe, expect, it } from "vitest";
import type { CloudProvider, PricesFile, Run } from "../data/types";
import { validatePricesFile } from "../data/validate";
import {
  buildBenchmarkCostRows,
  buildLanguageCostRows,
  buildRunCostText,
  computeCostBreakdown,
  computeUploadFeasibility,
  describeFeasibility,
  egressCostUsd,
  egressGibPerMonth,
  getCostRun,
  getMonthlyCost,
  getWireTraffic,
  safeHttpUrl,
} from "./cost";
import { buildHardwareBars, getHardwareLanguages, pickLanguage } from "./hardware";
import { parseHash } from "./route";
import { makeRun, makeStep } from "./testFixtures";
import { formatMoney } from "./units";

const GIB = 1024 ** 3;
const HOURS = 730;
const EGRESS = { included_gib: 100, usd_per_gib: 0.1, status: "third-party", source_url: "https://x.example", note: "" } as const;

function makeProvider(overrides: Partial<CloudProvider> = {}): CloudProvider {
  return {
    id: "aws", name: "AWS", instance: "c7i.xlarge", vcpu: 4, ram_gib: 8, hourly_usd: 0.2, monthly_usd: 100,
    status: "third-party", source_url: "https://example.com", note: "", egress: EGRESS, ...overrides,
  };
}

const makeHome = (overrides: Partial<CloudProvider> = {}): CloudProvider =>
  makeProvider({
    id: "home", name: "Home", kind: "self-hosted", host_label: "home", monthly_usd: null, hourly_usd: null, egress: undefined,
    hardware_usd: 360, lifetime_months: 36, power_watts: 100, electricity_usd_per_kwh: 0.1, internet_monthly_usd: 20,
    upload_mbit: 100, ...overrides,
  });

const makePrices = (providers: CloudProvider[]): PricesFile => ({
  updated_at: "2026-12-24", currency: "USD", hours_per_month: HOURS, providers,
  benchmark_plan: { machines: 2, hours_low: 100, hours_mid: 200, hours_high: 300, setup_hours: 10, note: "" },
});

// 1,260 application bytes and 20 packets each second: 1,260 + 20 x 28 = 1,820 wire bytes (UDP).
const trafficStep = (overrides = {}) =>
  makeStep({ clients: 5000, server_bytes_out_per_client_per_sec: 1260, server_packets_out_per_client_per_sec: 20, ...overrides });

const run4 = (overrides: Partial<Run> = {}): Run =>
  makeRun({ vcpu: 4, capacity_clients: 5000, steps: [trafficStep()], ...overrides });

describe("getCostRun", () => {
  it("takes the best valid 4 vCPU UDP echo run", () => {
    const runs = [run4({ capacity_clients: 4000 }), run4({ capacity_clients: 6000 }), run4({ capacity_clients: 9000, valid: false })];
    expect(getCostRun(runs, "go")?.capacity_clients).toBe(6000);
  });
  it("ignores other scenarios, CPU sizes, transports, development runs, dirty runs and languages", () => {
    const runs = [
      run4({ scenario: "room" }), run4({ vcpu: 1 }), run4({ transport: "ws" }), run4({ capacity_clients: 0 }),
      run4({ host: { os: "darwin", arch: "arm64", cpu_count: 10 } }), run4({ lang: "rust" }), run4({ dirty: true }),
    ];
    expect(getCostRun(runs, "go")).toBeNull();
  });
  it("uses only runs of the host label, and unlabelled runs have the label empty", () => {
    const runs = [run4({ host_label: "aws", capacity_clients: 9000 }), run4({ host_label: "home", capacity_clients: 3000 }), run4({ capacity_clients: 100 })];
    expect(getCostRun(runs, "go", "home")?.capacity_clients).toBe(3000);
    expect(getCostRun(runs, "go", "")?.capacity_clients).toBe(100);
    expect(getCostRun(runs, "go", "other")).toBeNull();
    expect(getCostRun(runs, "go")?.capacity_clients).toBe(9000);
  });
});

describe("wire traffic", () => {
  it("adds 28 header bytes for each UDP packet", () => {
    expect(getWireTraffic(run4())).toEqual({ bytesPerClientPerSec: 1820, isApplicationOnly: false });
  });
  it("adds 52 header bytes for each WebSocket packet", () => {
    expect(getWireTraffic(run4({ transport: "ws" }))?.bytesPerClientPerSec).toBe(1260 + 20 * 52);
  });
  it("is a lower bound without a packet rate, and null without traffic", () => {
    const noPackets = run4({ steps: [trafficStep({ server_packets_out_per_client_per_sec: 0 })] });
    expect(getWireTraffic(noPackets)).toEqual({ bytesPerClientPerSec: 1260, isApplicationOnly: true });
    expect(getWireTraffic(makeRun())).toBeNull();
  });
});

describe("egress maths", () => {
  it("is bytes x players x seconds in GiB", () => {
    const gib = egressGibPerMonth({ bytesOutPerClientPerSec: 1820, players: 1000, hoursPerMonth: HOURS });
    expect(gib).toBeCloseTo((1820 * 1000 * HOURS * 3600) / GIB);
    expect(egressGibPerMonth({ bytesOutPerClientPerSec: GIB, players: 1, hoursPerMonth: 1 / 3600 })).toBeCloseTo(1);
  });
  it("charges only above the included GiB", () => {
    expect(egressCostUsd(100, EGRESS)).toBe(0);
    expect(egressCostUsd(50, EGRESS)).toBe(0);
    expect(egressCostUsd(150, EGRESS)).toBeCloseTo(5);
  });
});

describe("getMonthlyCost", () => {
  it("uses the cloud price and reports a missing one", () => {
    expect(getMonthlyCost(makeProvider(), HOURS)).toEqual({ usd: 100, missingFields: [] });
    expect(getMonthlyCost(makeProvider({ monthly_usd: null }), HOURS)).toEqual({ usd: null, missingFields: ["monthly_usd"] });
  });
  it("adds hardware / lifetime, power and internet for a self-hosted provider", () => {
    // 360 / 36 = 10, 0.1 kW x 730 h x 0.1 = 7.3, internet 20
    expect(getMonthlyCost(makeHome(), HOURS).usd).toBeCloseTo(37.3);
  });
  it("names every missing field", () => {
    const result = getMonthlyCost(makeHome({ hardware_usd: null, power_watts: null }), HOURS);
    expect(result.usd).toBeNull();
    expect(result.missingFields).toEqual(["hardware_usd", "power_watts"]);
  });
});

describe("upload feasibility", () => {
  it("needs bytes x 1000 players x 8 bits in Mbit/s", () => {
    expect(computeUploadFeasibility(1820, 100).neededMbit).toBeCloseTo(14.56);
  });
  it("compares with the upload speed and handles unknown", () => {
    expect(computeUploadFeasibility(1820, 100)).toMatchObject({ isEnough: true });
    expect(computeUploadFeasibility(1820, 10)).toMatchObject({ isEnough: false });
    expect(computeUploadFeasibility(1820, 14.56).isEnough).toBe(true);
    expect(computeUploadFeasibility(1820, null)).toMatchObject({ isEnough: null, ratio: null });
    expect(describeFeasibility(computeUploadFeasibility(1820, 100)).icon).toBe("✔");
    expect(describeFeasibility(computeUploadFeasibility(1820, 10)).icon).toBe("✖");
    expect(describeFeasibility(computeUploadFeasibility(1820, null)).text).toMatch(/unknown/);
  });
});

describe("computeCostBreakdown", () => {
  it("adds the server cost and the bandwidth cost", () => {
    const cost = computeCostBreakdown(makeProvider(), run4(), HOURS);
    expect(cost.instanceUsd).toBeCloseTo(20);
    expect(cost.egressGib).toBeCloseTo((1820 * 1000 * HOURS * 3600) / GIB);
    expect(cost.totalUsd).toBeCloseTo(20 + (cost.egressUsd ?? 0));
    expect(cost.reason).toBeNull();
  });
  it("gives n/a with a reason, never 0", () => {
    expect(computeCostBreakdown(makeProvider({ monthly_usd: null }), run4(), HOURS)).toMatchObject({ instanceUsd: null, totalUsd: null, reason: "missing monthly_usd" });
    expect(computeCostBreakdown(makeProvider({ egress: undefined }), run4(), HOURS)).toMatchObject({ totalUsd: null, reason: "bandwidth price not set" });
    expect(computeCostBreakdown(makeProvider(), run4({ steps: [makeStep({ clients: 5000 })] }), HOURS)).toMatchObject({ egressUsd: null, reason: "traffic not measured" });
    expect(computeCostBreakdown(makeProvider({ host_label: "aws" }), null, HOURS).reason).toBe("no run on this hardware");
    expect(computeCostBreakdown(makeProvider(), null, HOURS).reason).toBe("no valid 4 vCPU UDP echo run");
  });
  it("uses the flat internet plan for a self-hosted provider", () => {
    const cost = computeCostBreakdown(makeHome(), run4(), HOURS);
    expect(cost.totalUsd).toBeCloseTo(37.3 / 5);
    expect(cost.egressUsd).toBeNull();
    expect(cost.feasibility?.isEnough).toBe(true);
  });
  it("names the missing home fields in the reason", () => {
    expect(computeCostBreakdown(makeHome({ hardware_usd: null }), run4(), HOURS).reason).toBe("missing hardware_usd");
  });
});

describe("buildLanguageCostRows", () => {
  it("gives each provider the capacity of its own hardware", () => {
    const runs = [run4({ host_label: "aws", capacity_clients: 5000 }), run4({ host_label: "home", capacity_clients: 2500, cpu_model: "Xeon" })];
    const prices = makePrices([makeProvider({ host_label: "aws" }), makeHome(), makeProvider({ id: "do", host_label: "do-c4" })]);
    const [row] = buildLanguageCostRows(runs, prices);
    expect(row.costs.aws.run?.capacityClients).toBe(5000);
    expect(row.costs.home.run).toMatchObject({ capacityClients: 2500, cpuModel: "Xeon", hostLabel: "home" });
    expect(row.costs.do.reason).toBe("no run on this hardware");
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
  const prices = makePrices([makeProvider({ id: "a" }), makeProvider({ id: "do", name: "DigitalOcean", monthly_usd: 50, egress: { ...EGRESS, included_gib: 100000 } }), makeProvider({ id: "t", name: "Tencent", monthly_usd: null })]);
  it("shows server and bandwidth for each priced provider", () => {
    const text = buildRunCostText(run4(), prices) ?? "";
    expect(text).toMatch(/^Cost per 1,000 players: \$\d+\.\d\d per month on AWS \(server \$20\.00, bandwidth \$\d+\.\d\d\), \$10\.00 on DigitalOcean \(server \$10\.00, bandwidth \$0\.00\)\.$/);
  });
  it("says server only when the traffic is unknown", () => {
    expect(buildRunCostText(run4({ steps: [makeStep({ clients: 5000 })] }), prices)).toContain("(server only, bandwidth n/a)");
  });
  it("skips providers of other hardware and gives null without 4 vCPU or prices", () => {
    const homeOnly = makePrices([makeProvider({ host_label: "aws" })]);
    expect(buildRunCostText(run4({ host_label: "home" }), homeOnly)).toBeNull();
    expect(buildRunCostText(makeRun({ vcpu: 1 }), prices)).toBeNull();
    expect(buildRunCostText(run4({ capacity_clients: 0 }), prices)).toBeNull();
  });
});

describe("hardware bars", () => {
  const runs = [
    run4({ host_label: "aws", capacity_clients: 9000, cpu_model: "A" }), run4({ host_label: "aws", capacity_clients: 7000 }),
    run4({ host_label: "home", capacity_clients: 3000 }), run4({ capacity_clients: 100 }), run4({ lang: "rust" }),
    run4({ host_label: "bad", valid: false, capacity_clients: 1 }),
  ];
  const options = { scenario: "echo", transport: "udp", includeExcluded: false } as const;
  it("takes the median capacity of each host and names runs without a label", () => {
    const bars = buildHardwareBars(runs, { ...options, lang: "go" });
    expect(bars.map((bar) => [bar.label, bar.capacity, bar.runCount])).toEqual([["aws", 8000, 2], ["home", 3000, 1], ["unlabelled", 100, 1]]);
    expect(bars[0].cpuModel).toBe("A");
  });
  it("includes excluded runs on request, and lists languages", () => {
    expect(buildHardwareBars(runs, { ...options, lang: "go", includeExcluded: true })).toHaveLength(4);
    expect(getHardwareLanguages(runs, options)).toEqual(["go", "rust"]);
    expect(pickLanguage("rust", ["go", "rust"])).toBe("rust");
    expect(pickLanguage("lua", ["go", "rust"])).toBe("go");
    expect(pickLanguage(null, [])).toBeNull();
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
  it("accepts null prices, a self-hosted provider and a missing egress, and names a bad field", () => {
    const good = makePrices([makeProvider({ hourly_usd: null, monthly_usd: null, status: "unknown", egress: undefined }), makeHome({ ram_gib: null })]);
    expect(validatePricesFile(JSON.parse(JSON.stringify(good))).providers).toHaveLength(2);
    const bad = makePrices([makeProvider({ status: "guess" as never })]);
    expect(() => validatePricesFile(bad)).toThrow(/prices\.json: providers\[0\]\.status must be one of/);
    const badEgress = makePrices([makeProvider({ egress: { ...EGRESS, usd_per_gib: "x" as never } })]);
    expect(() => validatePricesFile(badEgress)).toThrow(/providers\[0\]\.egress\.usd_per_gib must be a finite number/);
    expect(() => validatePricesFile({ ...good, hours_per_month: "730" })).toThrow(/hours_per_month must be a finite number/);
  });
});
