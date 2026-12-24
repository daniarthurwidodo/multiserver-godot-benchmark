import { Footer } from "./components/Footer";
import { Nav } from "./components/Nav";
import { RunProgressPanel } from "./components/RunProgressPanel";
import { EmptyNotice, ErrorNotice, LoadingIndicator, SampleBanner } from "./components/Notices";
import { useHashRoute } from "./hooks/useHashRoute";
import { usePrices } from "./hooks/usePrices";
import { useProgress } from "./hooks/useProgress";
import { useRefreshOnProgress } from "./hooks/useRefreshOnProgress";
import { useRuns } from "./hooks/useRuns";
import { EMPTY_STATE_TEXT } from "./logic/constants";
import { DashboardView } from "./views/DashboardView";

const APP_TITLE = "Multiplayer server benchmark";

export function App() {
  const { state, reload } = useRuns();
  const route = useHashRoute();
  const pricesState = usePrices();
  const { progress, status, nowMs } = useProgress();
  useRefreshOnProgress(progress, reload);
  const file = state.status === "ready" ? state.file : null;

  return (
    <>
      <a className="skip-link" href="#main">Skip to content</a>
      <header className="app-header">
        <h1>{APP_TITLE}</h1>
        <Nav route={route} showCost={pricesState.status === "ready" || pricesState.status === "error"} />
      </header>
      {file?.sample && <SampleBanner />}
      <main id="main" tabIndex={-1}>
        <RunProgressPanel progress={progress} status={status} nowMs={nowMs} />
        {state.status === "loading" && <LoadingIndicator />}
        {state.status === "error" && <ErrorNotice message={state.message} />}
        {file !== null && file.runs.length === 0 && <EmptyNotice text={EMPTY_STATE_TEXT} />}
        {file !== null && file.runs.length > 0 && <DashboardView file={file} route={route} pricesState={pricesState} />}
      </main>
      <Footer file={file} />
    </>
  );
}
