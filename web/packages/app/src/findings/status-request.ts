import type { SetStatusBody } from "@bellucode/client";
/** Statuses that accept a reason and a snooze date. */
export const SNOOZE_STATUSES: readonly string[] = ["ignored", "accepted_risk"];
export const MAX_REASON_LENGTH = 1024;
/** Builds the status change body. `reason` and `until` are sent only for snooze statuses and only when set. */
export function buildStatusRequest(status: string, reason?: string, until?: string): SetStatusBody {
  const body: SetStatusBody = { status };
  if (!SNOOZE_STATUSES.includes(status)) return body;
  if (reason) body.reason = reason;
  if (until) body.until = until;
  return body;
}
