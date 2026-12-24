export type Route = { name: "overview" } | { name: "compare" } | { name: "cost" } | { name: "run"; runName: string };

const COMPARE_HASH = "#/compare";
const COST_HASH = "#/cost";
const RUN_HASH_PREFIX = "#/run/";

export const OVERVIEW_HREF = "#/";
export const COMPARE_HREF = COMPARE_HASH;
export const COST_HREF = COST_HASH;
export const runHref = (runName: string): string => `${RUN_HASH_PREFIX}${encodeURIComponent(runName)}`;

export function parseHash(hash: string): Route {
  if (hash === COMPARE_HASH) return { name: "compare" };
  if (hash === COST_HASH) return { name: "cost" };
  if (!hash.startsWith(RUN_HASH_PREFIX)) return { name: "overview" };
  const encodedName = hash.slice(RUN_HASH_PREFIX.length);
  try {
    return { name: "run", runName: decodeURIComponent(encodedName) };
  } catch {
    return { name: "overview" };
  }
}
