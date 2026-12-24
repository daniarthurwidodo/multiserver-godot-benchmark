import type { RunProgress } from "./types";
import { validateRunProgress } from "./validate";

// Relative URL: same rule as the runs file.
export const PROGRESS_URL = "data/progress.json";

// Null means "no progress to show": no file, a half-written file, a file that does not
// validate, or a server that is down. The next poll tries again. Only an abort is thrown.
export async function fetchProgress(signal: AbortSignal): Promise<RunProgress | null> {
  try {
    const response = await fetch(PROGRESS_URL, { signal, cache: "no-store" });
    if (!response.ok) return null;
    return validateRunProgress(await response.json());
  } catch (error) {
    if (signal.aborted) throw error;
    return null;
  }
}
