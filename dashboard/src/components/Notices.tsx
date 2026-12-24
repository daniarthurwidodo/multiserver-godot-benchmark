import { DEV_BANNER_TEXT, SAMPLE_BANNER_TEXT } from "../logic/constants";
import { OVERVIEW_HREF } from "../logic/route";

export function LoadingIndicator() {
  return (
    <p className="notice" role="status">
      Loading runs...
    </p>
  );
}

export function ErrorNotice({ message }: { message: string }) {
  return (
    <div className="notice notice-error" role="alert">
      <strong>Could not show the data.</strong>
      <pre>{message}</pre>
    </div>
  );
}

export function EmptyNotice({ text }: { text: string }) {
  return <p className="notice">{text}</p>;
}

export function DevBanner() {
  return (
    <p className="banner banner-warning" role="status">
      <span aria-hidden="true">⚠ </span>
      {DEV_BANNER_TEXT}
    </p>
  );
}

export function SampleBanner() {
  return (
    <p className="banner banner-sample" role="status">
      <span aria-hidden="true">⚠ </span>
      {SAMPLE_BANNER_TEXT}: fake numbers for UI development.
    </p>
  );
}

export function RunNotFound({ runName }: { runName: string }) {
  return (
    <p className="notice notice-error" role="alert">
      No run named "{runName}". <a href={OVERVIEW_HREF}>Back to the overview</a>.
    </p>
  );
}
