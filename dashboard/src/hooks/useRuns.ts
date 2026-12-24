import { useEffect, useState } from "react";
import { fetchRunsFile } from "../data/fetchRuns";
import type { RunsFile } from "../data/types";

export type RunsState =
  | { status: "loading" }
  | { status: "error"; message: string }
  | { status: "ready"; file: RunsFile };

export function useRuns(): RunsState {
  const [state, setState] = useState<RunsState>({ status: "loading" });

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
  }, []);

  return state;
}
