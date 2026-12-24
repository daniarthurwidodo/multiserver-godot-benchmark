import { STABILITY_MAX_MEMORY_CHANGE } from "../logic/constants";
import type { MemoryStability } from "../logic/timeline";
import { formatFractionAsPercent, formatMibValue } from "../logic/units";

export function MemoryStabilityNotice({ stability }: { stability: MemoryStability }) {
  const limitText = formatFractionAsPercent(STABILITY_MAX_MEMORY_CHANGE);
  const verdict = stability.isStable ? "✔ pass" : "✖ FAIL";
  return (
    <p className={stability.isStable ? "notice" : "notice notice-error"} role="status">
      AC13 memory check: {verdict}. Minutes 10 to 20: {formatMibValue(stability.referenceMib)} MiB. Last 10 minutes:{" "}
      {formatMibValue(stability.lastMib)} MiB. Change {formatFractionAsPercent(stability.changeFraction)} % (limit {limitText} %).
    </p>
  );
}
