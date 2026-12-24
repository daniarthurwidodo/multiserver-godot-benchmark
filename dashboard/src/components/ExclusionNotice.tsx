import type { ExclusionReason } from "../logic/constants";

const REASON_LABELS: Record<ExclusionReason, string> = {
  invalid: "invalid",
  dirty: "dirty",
  development: "development-only",
};

export function ExclusionNotice({ counts, isIncluded }: { counts: Record<ExclusionReason, number>; isIncluded: boolean }) {
  const parts = (Object.keys(counts) as ExclusionReason[])
    .filter((reason) => counts[reason] > 0)
    .map((reason) => `${counts[reason]} ${REASON_LABELS[reason]}`);
  if (parts.length === 0) return null;
  const action = isIncluded ? "Included in the comparison" : "Excluded from the comparison";
  return (
    <p className="notice" role="status">
      {action}: {parts.join(", ")}. {isIncluded ? "Clear" : "Tick"} the box above to {isIncluded ? "exclude" : "include"} them.
    </p>
  );
}
