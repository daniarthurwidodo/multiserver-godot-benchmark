import { EmptyNotice, RunNotFound } from "../components/Notices";
import type { Build, RunsFile } from "../data/types";
import { useFilters } from "../hooks/useFilters";
import { EMPTY_STATE_TEXT } from "../logic/constants";
import type { Route } from "../logic/route";
import { findRun } from "../logic/runs";
import { CompareView } from "./CompareView";
import { OverviewView } from "./OverviewView";
import { RunDetailView } from "./RunDetailView";

const NO_BUILDS: Build[] = [];

export function DashboardView({ file, route }: { file: RunsFile; route: Route }) {
  const filterState = useFilters(file.runs);
  const { filters } = filterState;

  if (route.name === "run") {
    const run = findRun(file.runs, route.runName);
    return run ? <RunDetailView run={run} /> : <RunNotFound runName={route.runName} />;
  }
  if (filters === null) return <EmptyNotice text={EMPTY_STATE_TEXT} />;
  if (route.name === "compare") return <CompareView runs={file.runs} filters={filters} filterState={filterState} />;
  return <OverviewView runs={file.runs} builds={file.builds ?? NO_BUILDS} filters={filters} filterState={filterState} />;
}
