import { useMemo, useState } from "react";
import type { Run } from "../data/types";
import { getFilterOptions, resolveFilters, type FilterOptions, type FilterSelection } from "../logic/filters";
import type { Filters } from "../logic/runs";

export interface FilterState {
  filters: Filters | null;
  options: FilterOptions;
  update: (change: FilterSelection) => void;
}

export function useFilters(runs: Run[]): FilterState {
  const [selection, setSelection] = useState<FilterSelection>({});
  const options = useMemo(() => getFilterOptions(runs), [runs]);
  const filters = useMemo(() => resolveFilters(selection, options), [selection, options]);
  const update = (change: FilterSelection) => setSelection((current) => ({ ...current, ...filters, ...change }));
  return { filters, options, update };
}
