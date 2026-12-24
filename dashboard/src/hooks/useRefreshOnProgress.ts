import { useEffect, useRef } from "react";
import type { RunProgress } from "../data/types";
import { shouldRefreshRuns, type ProgressKey } from "../logic/progress";

// Calls `reload` when the progress file shows a new run or a finished run.
export function useRefreshOnProgress(progress: RunProgress | null, reload: () => void): void {
  const previousKey = useRef<ProgressKey | null>(null);
  const runName = progress?.run_name;
  const state = progress?.state;

  useEffect(() => {
    const currentKey = runName !== undefined && state !== undefined ? { runName, state } : null;
    const shouldReload = shouldRefreshRuns(previousKey.current, currentKey);
    previousKey.current = currentKey;
    if (shouldReload) reload();
  }, [runName, state, reload]);
}
