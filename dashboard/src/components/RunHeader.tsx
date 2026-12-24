import type { Run } from "../data/types";
import { SCENARIO_LABELS, TRANSPORT_LABELS } from "../logic/constants";
import { languageLabel, vcpuLabel } from "../logic/language";
import { formatFractionAsPercent, formatMs } from "../logic/units";
import { RunBadges } from "./Badges";

export function RunHeader({ run }: { run: Run }) {
  const { host, limits } = run;
  return (
    <header className="run-header">
      <h2>{run.run_name}</h2>
      <RunBadges run={run} />
      <dl>
        <dt>Language</dt>
        <dd>{languageLabel(run.lang)}</dd>
        <dt>Scenario</dt>
        <dd>{SCENARIO_LABELS[run.scenario]}, {TRANSPORT_LABELS[run.transport]}, {vcpuLabel(run.vcpu)}</dd>
        <dt>Host</dt>
        <dd>{host.os} {host.arch}, {host.cpu_count} CPUs</dd>
        <dt>Commit</dt>
        <dd><code>{run.commit}</code>{run.dirty ? " (dirty)" : ""}</dd>
        <dt>Started</dt>
        <dd>{run.started_at}</dd>
        <dt>Limits</dt>
        <dd>p99 RTT below {formatMs(limits.rtt_p99_us)} ms, error rate below {formatFractionAsPercent(limits.error_rate)} %</dd>
        <dt>Server command</dt>
        <dd><code>{run.server_command.join(" ")}</code></dd>
      </dl>
    </header>
  );
}
