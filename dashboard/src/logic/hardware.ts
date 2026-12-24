import type { Run, Scenario, Transport } from "../data/types";
import { COST_VCPU, UNLABELLED_HOST_TEXT } from "./constants";
import { orderLanguages } from "./series";
import { groupBy, median } from "./stats";
import { selectComparedRuns } from "./runs";

export interface HardwareBar {
  hostLabel: string;
  label: string;
  capacity: number;
  runCount: number;
  cpuModel: string;
}

export interface HardwareOptions {
  scenario: Scenario;
  transport: Transport;
  includeExcluded: boolean;
}

interface HardwareSelection extends HardwareOptions {
  lang: string;
}

const matchesCondition = (run: Run, { scenario, transport }: HardwareOptions): boolean =>
  run.scenario === scenario && run.transport === transport && run.vcpu === COST_VCPU;

// Languages that have a run for the scenario, the transport and 4 vCPU.
export const getHardwareLanguages = (runs: Run[], options: HardwareOptions): string[] =>
  orderLanguages(runs.filter((run) => matchesCondition(run, options)).map((run) => run.lang));

// Median capacity of one language on each hardware. Runs without a label share one bar.
export function buildHardwareBars(runs: Run[], selection: HardwareSelection): HardwareBar[] {
  const matching = runs.filter((run) => run.lang === selection.lang && matchesCondition(run, selection));
  const byHost = groupBy(selectComparedRuns(matching, selection.includeExcluded), (run) => run.host_label ?? "");
  const bars = [...byHost].map(([hostLabel, hostRuns]) => ({
    hostLabel,
    label: hostLabel === "" ? UNLABELLED_HOST_TEXT : hostLabel,
    capacity: median(hostRuns.map((run) => run.capacity_clients)) ?? 0,
    runCount: hostRuns.length,
    cpuModel: hostRuns.find((run) => run.cpu_model)?.cpu_model ?? "",
  }));
  return bars.sort((a, b) => b.capacity - a.capacity);
}

export function pickLanguage(requested: string | null, languages: string[]): string | null {
  if (requested !== null && languages.includes(requested)) return requested;
  return languages[0] ?? null;
}
