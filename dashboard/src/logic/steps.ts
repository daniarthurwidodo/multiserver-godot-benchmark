import type { Step } from "../data/types";

export const FAIL_PREFIX = "FAIL";
export const PASS_TEXT = "pass";

export function repliesPerSecond(step: Step): number {
  return step.seconds > 0 ? step.packets_in / step.seconds : 0;
}

export function formatStepResult(step: Step): string {
  if (step.passed) return PASS_TEXT;
  return step.fail_reasons === "" ? FAIL_PREFIX : `${FAIL_PREFIX}: ${step.fail_reasons}`;
}
