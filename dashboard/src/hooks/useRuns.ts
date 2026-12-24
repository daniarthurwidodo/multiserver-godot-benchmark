import { useCallback, useEffect, useState } from "react";
import { fetchRunsFile } from "../data/fetchRuns";
import type { RunsFile } from "../data/types";

export type RunsState =
  | { status: "loading" }
  | { status: "error"; message: string }
  | { status: "ready"; file: RunsFile };

export interface RunsResource {
  state: RunsState;
  reload: () => void;
}

export function useRuns(): RunsResource {
  const [state, setState] = useState<RunsState>({ status: "loading" });
  const [reloadCount, setReloadCount] = useState(0);
  // A reload keeps the old data on screen until the new file arrives: no loading flash.
  const reload = useCallback(() => setReloadCount((count) => count + 1), []);

  useEffect(() => {
    const controller = new AbortController();
    async function load() {
      try {
        const file = await fetchRunsFile(controller.signal);
        setState({ status: "ready", file });
      } catch (error) {
        if (controller.signal.aborted) return;
        setState({ status: "error", message: error instanceof Error ? error.message : String(error) });
      }
    }
    void load();
    return () => controller.abort();
  }, [reloadCount]);

  return { state, reload };
}
