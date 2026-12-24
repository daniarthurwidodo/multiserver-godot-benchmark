import type { RunsFile } from "./types";
import { validateRunsFile } from "./validate";

// Relative URL: the app works under any base path and from a static file server.
export const RUNS_URL = "data/runs.json";
const MISSING_FILE_HINT = "Run `make dashboard-data` to create it.";

export async function fetchRunsFile(signal: AbortSignal): Promise<RunsFile> {
  let response: Response;
  try {
    response = await fetch(RUNS_URL, { signal, cache: "no-store" });
  } catch (error) {
    if (signal.aborted) throw error;
    throw new Error(`Could not load ${RUNS_URL}: ${errorText(error)}`);
  }
  if (!response.ok) {
    throw new Error(`Could not load ${RUNS_URL}: HTTP ${response.status}. ${MISSING_FILE_HINT}`);
  }
  return validateRunsFile(await parseJson(response));
}

async function parseJson(response: Response): Promise<unknown> {
  try {
    return await response.json();
  } catch (error) {
    // A static server may answer a missing file with index.html.
    throw new Error(`${RUNS_URL} is not valid JSON (${errorText(error)}). ${MISSING_FILE_HINT}`);
  }
}

function errorText(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}
