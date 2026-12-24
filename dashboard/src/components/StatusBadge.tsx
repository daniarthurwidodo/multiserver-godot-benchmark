import type { PriceStatus } from "../data/types";
import { Badge } from "./Badges";

const STATUS_BADGES: Record<PriceStatus, { icon: string; tone: "ok" | "warn" | "bad" }> = {
  "third-party": { icon: "ℹ", tone: "ok" },
  estimate: { icon: "≈", tone: "warn" },
  unknown: { icon: "?", tone: "bad" },
};

export function PriceStatusBadge({ status }: { status: PriceStatus }) {
  return <Badge {...STATUS_BADGES[status]} text={status} />;
}
