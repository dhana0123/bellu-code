export type UsageWarningState = { visible: boolean; suppressed: boolean };
export type UsageWarningEvent = { type: "usage"; used: number; limit: number } | { type: "dismiss" } | { type: "compacted" };

export const initialUsageWarning: UsageWarningState = { visible: false, suppressed: false };

/** Whole-number share of the limit in use; 0 when the limit is not positive. */
export function percent(used: number, limit: number): number {
  if (!(limit > 0) || !Number.isFinite(used) || !Number.isFinite(limit)) return 0;
  return Math.round((used / limit) * 100);
}

// used/limit >= 0.8, computed without float division.
const high = (used: number, limit: number) => limit > 0 && used * 5 >= limit * 4;

export function reduceUsageWarning(state: UsageWarningState, event: UsageWarningEvent): UsageWarningState {
  if (event.type === "usage") {
    if (!high(event.used, event.limit)) return { visible: false, suppressed: false };
    return { visible: !state.suppressed, suppressed: state.suppressed };
  }
  // dismiss / compacted: suppress only while the warning applies.
  if (!state.visible) return state;
  return { visible: false, suppressed: true };
}
