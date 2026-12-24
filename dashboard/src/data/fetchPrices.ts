import type { PricesFile } from "./types";
import { validatePricesFile } from "./validate";

export const PRICES_URL = "data/prices.json";

function parsePrices(body: string): PricesFile {
  let parsed: unknown;
  try {
    parsed = JSON.parse(body);
  } catch (error) {
    throw new Error(`${PRICES_URL} is not valid JSON (${error instanceof Error ? error.message : String(error)})`);
  }
  return validatePricesFile(parsed);
}

// Null means "no price file": the cost views stay hidden and no error shows.
// A file that exists but is wrong throws, so the owner sees the field to fix.
export async function fetchPrices(signal: AbortSignal): Promise<PricesFile | null> {
  const response = await fetch(PRICES_URL, { signal, cache: "no-store" });
  if (!response.ok) return null;
  const body = await response.text();
  // A static server may answer a missing file with index.html.
  if (body.trimStart().startsWith("<")) return null;
  return parsePrices(body);
}
