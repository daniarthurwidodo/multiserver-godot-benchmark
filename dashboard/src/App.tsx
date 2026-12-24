import { EmptyNotice, ErrorNotice, LoadingIndicator, SampleBanner } from "./components/Notices";
import type { Build, RunsFile } from "./data/types";
import { useFilters } from "./hooks/useFilters";
import { useHashRoute } from "./hooks/useHashRoute";
import { useRuns } from "./hooks/useRuns";
import { EMPTY_STATE_TEXT, SAMPLE_BANNER_TEXT } from "./logic/constants";
import { COMPARE_HREF, OVERVIEW_HREF, type Route } from "./logic/route";
import { findRun } from "./logic/runs";
import { CompareView } from "./views/CompareView";
import { OverviewView } from "./views/OverviewView";
import { RunDetailView, RunNotFound } from "./views/RunDetailView";

const NO_BUILDS: Build[] = [];
const APP_TITLE = "Multiplayer server benchmark";

function Nav({ route }: { route: Route }) {
  return (
    <nav aria-label="Main">
      <a href={OVERVIEW_HREF} aria-current={route.name === "overview" ? "page" : undefined}>
        Overview
      </a>
      <a href={COMPARE_HREF} aria-current={route.name === "compare" ? "page" : undefined}>
        Compare
      </a>
    </nav>
  );
}

function Dashboard({ file, route }: { file: RunsFile; route: Route }) {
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

function Footer({ file }: { file: RunsFile | null }) {
  if (file === null) return <footer />;
  return (
    <footer>
      Data generated at {file.generated_at}. {file.runs.length} runs.
      {file.sample ? ` ${SAMPLE_BANNER_TEXT}.` : ""}
    </footer>
  );
}

export function App() {
  const state = useRuns();
  const route = useHashRoute();
  const file = state.status === "ready" ? state.file : null;

  return (
    <>
      <a className="skip-link" href="#main">Skip to content</a>
      <header className="app-header">
        <h1>{APP_TITLE}</h1>
        <Nav route={route} />
      </header>
      {file?.sample && <SampleBanner />}
      <main id="main" tabIndex={-1}>
        {state.status === "loading" && <LoadingIndicator />}
        {state.status === "error" && <ErrorNotice message={state.message} />}
        {file !== null && file.runs.length === 0 && <EmptyNotice text={EMPTY_STATE_TEXT} />}
        {file !== null && file.runs.length > 0 && <Dashboard file={file} route={route} />}
      </main>
      <Footer file={file} />
    </>
  );
}
