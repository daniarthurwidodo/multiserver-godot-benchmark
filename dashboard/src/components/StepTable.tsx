import type { Step } from "../data/types";
import { formatStepResult, repliesPerSecond } from "../logic/steps";
import { formatFractionAsPercent, formatInteger, formatKibOrNa, formatMibOrNa, formatMs, formatPercent } from "../logic/units";

const RESULT_HEADER = "Result";
const HEADERS = [
  "Clients",
  "p50 (ms)",
  "p95 (ms)",
  "p99 (ms)",
  "max (ms)",
  "Replies/s",
  "Loss (%)",
  "Errors",
  "Disconnects",
  "Loadgen CPU (%)",
  "Server CPU (%)",
  "RAM peak (MiB)",
  "RAM / client (KiB)",
  "GC max (µs)",
  RESULT_HEADER,
];

function StepRow({ step }: { step: Step }) {
  return (
    <tr className={step.passed ? undefined : "row-fail"}>
      <th scope="row" className="num">{formatInteger(step.clients)}</th>
      <td className="num">{formatMs(step.rtt_p50_us)}</td>
      <td className="num">{formatMs(step.rtt_p95_us)}</td>
      <td className="num">{formatMs(step.rtt_p99_us)}</td>
      <td className="num">{formatMs(step.rtt_max_us)}</td>
      <td className="num">{formatInteger(repliesPerSecond(step))}</td>
      <td className="num">{formatFractionAsPercent(step.loss_rate)}</td>
      <td className="num">{formatInteger(step.errors)}</td>
      <td className="num">{formatInteger(step.disconnects)}</td>
      <td className="num">{formatPercent(step.loadgen_cpu_percent)}</td>
      <td className="num">{formatPercent(step.server_cpu_percent)}</td>
      <td className="num">{formatMibOrNa(step.server_mem_peak_bytes)}</td>
      <td className="num">{formatKibOrNa(step.server_mem_per_client_bytes)}</td>
      <td className="num">{formatInteger(step.server_gc_pause_max_us)}</td>
      <td>
        <span aria-hidden="true">{step.passed ? "✔ " : "✖ "}</span>
        {formatStepResult(step)}
      </td>
    </tr>
  );
}

export function StepTable({ steps }: { steps: Step[] }) {
  return (
    <div className="table-scroll">
      <table>
        <caption>Load steps</caption>
        <thead>
          <tr>
            {HEADERS.map((header) => (
              <th key={header} scope="col" className={header === RESULT_HEADER ? undefined : "num"}>{header}</th>
            ))}
          </tr>
        </thead>
        <tbody>
          {steps.map((step) => (
            <StepRow key={step.step} step={step} />
          ))}
        </tbody>
      </table>
    </div>
  );
}
