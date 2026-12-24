import { SCENARIO_LABELS, TRANSPORT_LABELS } from "../logic/constants";
import type { FilterOptions, FilterSelection } from "../logic/filters";
import { vcpuLabel } from "../logic/language";
import type { Filters } from "../logic/runs";
import { SCENARIOS, TRANSPORTS } from "../data/types";

interface FilterBarProps {
  filters: Filters;
  options: FilterOptions;
  onChange: (change: FilterSelection) => void;
}

function isOneOf<T extends string>(allowed: readonly T[], value: string): value is T {
  return (allowed as readonly string[]).includes(value);
}

export function FilterBar({ filters, options, onChange }: FilterBarProps) {
  return (
    <form className="filter-bar" aria-label="Filters" onSubmit={(event) => event.preventDefault()}>
      <label>
        Scenario
        <select
          value={filters.scenario}
          onChange={(event) => isOneOf(SCENARIOS, event.target.value) && onChange({ scenario: event.target.value })}
        >
          {options.scenarios.map((scenario) => (
            <option key={scenario} value={scenario}>
              {SCENARIO_LABELS[scenario]}
            </option>
          ))}
        </select>
      </label>
      <label>
        Transport
        <select
          value={filters.transport}
          onChange={(event) => isOneOf(TRANSPORTS, event.target.value) && onChange({ transport: event.target.value })}
        >
          {options.transports.map((transport) => (
            <option key={transport} value={transport}>
              {TRANSPORT_LABELS[transport]}
            </option>
          ))}
        </select>
      </label>
      <label>
        CPU size
        <select value={filters.vcpu} onChange={(event) => onChange({ vcpu: Number(event.target.value) })}>
          {options.vcpus.map((vcpu) => (
            <option key={vcpu} value={vcpu}>
              {vcpuLabel(vcpu)}
            </option>
          ))}
        </select>
      </label>
      <label className="checkbox-label">
        <input
          type="checkbox"
          checked={filters.includeExcluded}
          onChange={(event) => onChange({ includeExcluded: event.target.checked })}
        />
        Include invalid, dirty and development runs
      </label>
    </form>
  );
}
