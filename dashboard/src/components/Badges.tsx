import type { Run } from "../data/types";
import type { ExclusionReason, SummaryFlag } from "../logic/constants";
import { FLAG_LABELS } from "../logic/constants";
import { getExclusionReasons, isStabilityRun } from "../logic/runs";

const EXCLUSION_BADGES: Record<ExclusionReason, { icon: string; text: string }> = {
  invalid: { icon: "✖", text: "invalid" },
  dirty: { icon: "⚠", text: "dirty" },
  development: { icon: "⚠", text: "dev only" },
};

const FLAG_ICONS: Record<SummaryFlag, string> = {
  rerun_needed: "↻",
  limit_not_found: "⚠",
  dev_only: "⚠",
  invalid: "✖",
  dirty: "⚠",
};

export function Badge({ icon, text, tone }: { icon: string; text: string; tone: "ok" | "warn" | "bad" }) {
  return (
    <span className={`badge badge-${tone}`}>
      <span aria-hidden="true">{icon} </span>
      {text}
    </span>
  );
}

export function ReasonBadges({ reasons }: { reasons: ExclusionReason[] }) {
  return (
    <>
      {reasons.map((reason) => (
        <Badge key={reason} {...EXCLUSION_BADGES[reason]} tone={reason === "invalid" ? "bad" : "warn"} />
      ))}
    </>
  );
}

export function RunBadges({ run }: { run: Run }) {
  const reasons = getExclusionReasons(run);
  return (
    <span className="badge-list">
      {reasons.length === 0 && <Badge icon="✔" text="valid" tone="ok" />}
      <ReasonBadges reasons={reasons} />
      {!run.limit_found && <Badge icon="⚠" text="limit not found" tone="warn" />}
      {isStabilityRun(run) && <Badge icon="⏱" text="stability run" tone="ok" />}
    </span>
  );
}

export function FlagBadges({ flags }: { flags: SummaryFlag[] }) {
  if (flags.length === 0) return <span>none</span>;
  return (
    <span className="badge-list">
      {flags.map((flag) => (
        <Badge key={flag} icon={FLAG_ICONS[flag]} text={FLAG_LABELS[flag]} tone={flag === "invalid" ? "bad" : "warn"} />
      ))}
    </span>
  );
}
