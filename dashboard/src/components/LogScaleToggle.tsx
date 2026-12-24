import type { LogScaleState } from "../hooks/useLogScale";

export function LogScaleToggle({ isLogScale, setLogScale }: LogScaleState) {
  return (
    <label className="checkbox-label">
      <input type="checkbox" checked={isLogScale} onChange={(event) => setLogScale(event.target.checked)} />
      Log scale
    </label>
  );
}
