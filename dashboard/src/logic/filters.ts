import { SCENARIOS, TRANSPORTS, type Run, type Scenario, type Transport } from "../data/types";
import type { Filters } from "./runs";

export interface FilterOptions {
  scenarios: Scenario[];
  transports: Transport[];
  vcpus: number[];
}

export type FilterSelection = Partial<Filters>;

export function getFilterOptions(runs: Run[]): FilterOptions {
  const present = <T extends string>(all: readonly T[], pick: (run: Run) => T): T[] =>
    all.filter((value) => runs.some((run) => pick(run) === value));
  const vcpus = [...new Set(runs.map((run) => run.vcpu))].sort((a, b) => a - b);
  return {
    scenarios: present(SCENARIOS, (run) => run.scenario),
    transports: present(TRANSPORTS, (run) => run.transport),
    vcpus,
  };
}

function pickOption<T>(wanted: T | undefined, options: T[]): T | undefined {
  return wanted !== undefined && options.includes(wanted) ? wanted : options[0];
}

// Returns null when the data has no runs to filter.
export function resolveFilters(selection: FilterSelection, options: FilterOptions): Filters | null {
  const scenario = pickOption(selection.scenario, options.scenarios);
  const transport = pickOption(selection.transport, options.transports);
  const vcpu = pickOption(selection.vcpu, options.vcpus);
  if (scenario === undefined || transport === undefined || vcpu === undefined) return null;
  return { scenario, transport, vcpu, includeExcluded: selection.includeExcluded ?? false };
}
