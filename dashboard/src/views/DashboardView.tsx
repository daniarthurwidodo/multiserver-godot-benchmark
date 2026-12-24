import { EmptyNotice, ErrorNotice, LoadingIndicator, RunNotFound } from "../components/Notices";
import type { Build, RunsFile } from "../data/types";
import { useFilters } from "../hooks/useFilters";
import type { PricesState } from "../hooks/usePrices";
import { EMPTY_STATE_TEXT, NO_PRICES_TEXT } from "../logic/constants";
import type { Route } from "../logic/route";
import { findRun } from "../logic/runs";
import { CompareView } from "./CompareView";
import { CostView } from "./CostView";
import { OverviewView } from "./OverviewView";
import { RunDetailView } from "./RunDetailView";

const NO_BUILDS: Build[] = [];

interface DashboardViewProps {
  file: RunsFile;
  route: Route;
  pricesState: PricesState;
}

function CostPage({ file, pricesState }: { file: RunsFile; pricesState: PricesState }) {
  if (pricesState.status === "loading") return <LoadingIndicator />;
  if (pricesState.status === "error") return <ErrorNotice message={pricesState.message} />;
  if (pricesState.status !== "ready") return <EmptyNotice text={NO_PRICES_TEXT} />;
  return <CostView runs={file.runs} prices={pricesState.prices} />;
}

export function DashboardView({ file, route, pricesState }: DashboardViewProps) {
  const filterState = useFilters(file.runs);
  const { filters } = filterState;

  if (route.name === "run") {
    const run = findRun(file.runs, route.runName);
    const prices = pricesState.status === "ready" ? pricesState.prices : null;
    return run ? <RunDetailView run={run} prices={prices} /> : <RunNotFound runName={route.runName} />;
  }
  if (route.name === "cost") return <CostPage file={file} pricesState={pricesState} />;
  if (filters === null) return <EmptyNotice text={EMPTY_STATE_TEXT} />;
  if (route.name === "compare") return <CompareView runs={file.runs} filters={filters} filterState={filterState} />;
  return <OverviewView runs={file.runs} builds={file.builds ?? NO_BUILDS} filters={filters} filterState={filterState} />;
}
