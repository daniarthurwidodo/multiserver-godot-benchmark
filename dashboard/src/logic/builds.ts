import type { Build } from "../data/types";
import { REFERENCE_OS, SECONDS_PAD_WIDTH, SECONDS_PER_MINUTE, type ExclusionReason } from "./constants";
import { groupBy } from "./stats";

export interface BuildRow {
  lang: string;
  latest: Build | null;
  buildCount: number;
  flags: ExclusionReason[];
}

export function formatBuildTime(totalSeconds: number): string {
  const wholeSeconds = Math.round(totalSeconds);
  const minutes = Math.floor(wholeSeconds / SECONDS_PER_MINUTE);
  const seconds = String(wholeSeconds % SECONDS_PER_MINUTE).padStart(SECONDS_PAD_WIDTH, "0");
  return `${minutes}:${seconds}`;
}

// Same flags and wording as the run badges.
export function getBuildFlags(build: Build): ExclusionReason[] {
  const flags: ExclusionReason[] = [];
  if (build.dirty) flags.push("dirty");
  if (build.host.os !== REFERENCE_OS) flags.push("development");
  return flags;
}

function findLatestBuild(builds: Build[]): Build | null {
  const newestFirst = [...builds].sort((a, b) => Date.parse(b.built_at) - Date.parse(a.built_at));
  return newestFirst[0] ?? null;
}

// One row for each language, also for a language with no build.
export function buildLatestBuildRows(builds: Build[], languages: string[]): BuildRow[] {
  const byLang = groupBy(builds, (build) => build.lang);
  return languages.map((lang) => {
    const langBuilds = byLang.get(lang) ?? [];
    const latest = findLatestBuild(langBuilds);
    return { lang, latest, buildCount: langBuilds.length, flags: latest ? getBuildFlags(latest) : [] };
  });
}
