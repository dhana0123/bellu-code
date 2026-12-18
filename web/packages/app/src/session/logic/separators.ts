import type { Message } from "@bellucode/client";

export type SeparatorKind = "date" | "turn";

const DAY_MS = 86_400_000;

function dayStart(ms: number): number {
  const d = new Date(ms);
  return new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
}

const sameDay = (a: number, b: number): boolean => dayStart(a) === dayStart(b);

/**
 * Which separator to draw before `next`. A date separator wins over a turn separator.
 * `prev` is the message just before `next` (null for the first); `turnHadTools` tells whether the turn before held a tool part.
 */
export function separatorBefore(prev: Message | null, next: Message, turnHadTools: boolean, now: number = Date.now()): SeparatorKind | null {
  if (next.synthetic) return null;
  if (!prev) return sameDay(next.time_created, now) ? null : "date";
  if (!sameDay(prev.time_created, next.time_created)) return "date";
  if (next.role !== "user") return null;
  const outcomeOff = prev.outcome !== undefined && prev.outcome !== "" && prev.outcome !== "completed";
  return turnHadTools || outcomeOff ? "turn" : null;
}

/** "Today", "Yesterday", or the date formatted for `locale`. */
export function dateLabel(ms: number, now: number, locale: string): string {
  const day = dayStart(ms);
  const today = dayStart(now);
  if (day === today) return "Today";
  // Round so DST shifts do not break the one-day difference.
  if (Math.round((today - day) / DAY_MS) === 1) return "Yesterday";
  return new Date(ms).toLocaleDateString(locale || undefined, { year: "numeric", month: "short", day: "numeric" });
}
