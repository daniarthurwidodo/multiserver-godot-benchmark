import type { RunProgress } from "../data/types";
import { useProgressModel } from "../hooks/useViewModels";
import type { ProgressStatus } from "../logic/progress";

interface RunProgressPanelProps {
  progress: RunProgress | null;
  status: ProgressStatus;
  nowMs: number;
}

export function RunProgressPanel({ progress, status, nowMs }: RunProgressPanelProps) {
  const model = useProgressModel(progress, status, nowMs);
  if (model === null) return null;

  return (
    <section className={`progress-panel progress-${model.tone}`} aria-label="Run progress">
      <p className="visually-hidden" role="status" aria-live="polite">
        {model.announcement}
      </p>
      <h2 className="progress-title">
        <span aria-hidden="true">{model.icon} </span>
        {model.title}
      </h2>
      <p>
        <strong>{model.runName}</strong> <span className="progress-summary">{model.summary}</span>
      </p>
      <progress max={100} value={model.percent} aria-label="Run progress" aria-valuetext={`${model.percent} percent`}>
        {model.percent}%
      </progress>
      <p>
        {model.percent} %. {model.stepLabel}
      </p>
      <dl className="progress-facts">
        <dt>Elapsed</dt>
        <dd>{model.elapsedText}</dd>
        <dt>Last p99</dt>
        <dd>{model.lastP99Text}</dd>
        <dt>Errors</dt>
        <dd>{model.errorsText}</dd>
        {model.memoryText !== null && (
          <>
            <dt>RAM</dt>
            <dd>{model.memoryText}</dd>
          </>
        )}
        {model.queueText !== null && (
          <>
            <dt>Queue</dt>
            <dd>{model.queueText}</dd>
          </>
        )}
      </dl>
    </section>
  );
}
