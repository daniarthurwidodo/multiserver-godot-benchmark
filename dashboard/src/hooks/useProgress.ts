import { useEffect, useState } from "react";
import { fetchProgress } from "../data/fetchProgress";
import type { RunProgress } from "../data/types";
import { PROGRESS_POLL_INTERVAL_MS } from "../logic/constants";
import { getProgressStatus, type ProgressStatus } from "../logic/progress";

export interface ProgressSnapshot {
  progress: RunProgress | null;
  status: ProgressStatus;
  nowMs: number;
}

interface PolledProgress {
  progress: RunProgress | null;
  checkedAtMs: number;
}

function sleepUnlessAborted(milliseconds: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve) => {
    const timerId = setTimeout(resolve, milliseconds);
    signal.addEventListener("abort", () => {
      clearTimeout(timerId);
      resolve();
    });
  });
}

export function useProgress(): ProgressSnapshot {
  const [polled, setPolled] = useState<PolledProgress>({ progress: null, checkedAtMs: Date.now() });

  useEffect(() => {
    const controller = new AbortController();
    // One loop, so a slow answer never causes two requests at the same time.
    async function pollUntilAborted() {
      while (!controller.signal.aborted) {
        try {
          const progress = await fetchProgress(controller.signal);
          setPolled({ progress, checkedAtMs: Date.now() });
        } catch (error) {
          if (controller.signal.aborted) return;
          throw error;
        }
        await sleepUnlessAborted(PROGRESS_POLL_INTERVAL_MS, controller.signal);
      }
    }
    void pollUntilAborted();
    return () => controller.abort();
  }, []);

  const { progress, checkedAtMs } = polled;
  return { progress, status: getProgressStatus(progress, checkedAtMs), nowMs: checkedAtMs };
}
