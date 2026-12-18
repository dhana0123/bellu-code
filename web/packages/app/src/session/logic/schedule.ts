import type { Schedule, ScheduleCondition, ScheduleWhen } from "@bellucode/client";

/** The four ways a schedule can fire. */
export type WhenKind = "in" | "at" | "every" | "cron";

export const WHEN_KINDS: readonly { id: WhenKind; label: string; placeholder: string }[] = [
  { id: "in", label: "Once, after", placeholder: "20 minutes" },
  { id: "at", label: "Once, at", placeholder: "2026-10-27T09:00" },
  { id: "every", label: "Every", placeholder: "1 hour" },
  { id: "cron", label: "Cron", placeholder: "0 9 * * 1-5" },
];

/** The `when` of a schedule request, or a problem to show. */
export function buildWhen(kind: WhenKind, value: string, tz?: string): ScheduleWhen | string {
  const v = value.trim();
  if (!v) return "Say when the schedule fires.";
  if (kind === "cron" && v.split(/\s+/).length !== 5 && !v.startsWith("@")) {
    return "A cron expression has five fields: minute hour day month weekday.";
  }
  const when: ScheduleWhen = { [kind]: v };
  const zone = tz?.trim();
  if (zone) when.tz = zone;
  return when;
}

/** "every 1 hour", "in 20 minutes", "at …", "cron …", with the zone when set. */
export function describeWhen(when: ScheduleWhen): string {
  const text = when.in
    ? `in ${when.in}`
    : when.at
      ? `at ${when.at}`
      : when.every
        ? `every ${when.every}`
        : when.cron
          ? `cron ${when.cron}`
          : "never";
  return when.tz ? `${text} (${when.tz})` : text;
}

/** How long until `at` (unix ms), coarse: "in 5m", "in 2h", "in 3d", "now". */
export function untilText(at: number, now: number): string {
  const s = Math.round((at - now) / 1000);
  if (s <= 0) return "now";
  if (s < 60) return `in ${s}s`;
  const m = Math.round(s / 60);
  if (m < 60) return `in ${m}m`;
  const h = Math.round(m / 60);
  if (h < 48) return `in ${h}h`;
  return `in ${Math.round(h / 24)}d`;
}

/** One status line of a schedule. */
export function scheduleLine(s: Schedule, now: number): string {
  if (s.status === "done" && s.last_outcome === "expired") return "Ended before its condition passed";
  if (s.status === "done") return s.run_count === 1 ? "Done, ran once" : `Done, ran ${s.run_count} times`;
  if (s.status === "paused") return "Paused";
  const next = s.next_due ? `Next ${untilText(s.next_due, now)}` : "Waiting";
  const left = s.remaining != null ? `, ${s.remaining} left` : "";
  const failed = s.last_outcome === "failed" && s.last_error ? ` · last run failed: ${s.last_error}` : "";
  const checked = s.last_outcome === "checked" ? ` · checked ${s.check_count}×, not yet` : "";
  return next + left + checked + failed;
}

/** Active and paused schedules first (soonest first), then done ones. */
export function sortSchedules(list: readonly Schedule[]): Schedule[] {
  const rank = (s: Schedule) => (s.status === "done" ? 1 : 0);
  return [...list].sort((a, b) => rank(a) - rank(b) || (a.next_due ?? Infinity) - (b.next_due ?? Infinity) || a.time_created - b.time_created);
}

/** Applies a schedule event to a list of one session. */
export function applyScheduleEvent(list: readonly Schedule[], sessionId: string, event: { type: string; data: unknown }): Schedule[] | null {
  if (event.type === "schedule.updated") {
    const s = (event.data as { schedule: Schedule }).schedule;
    if (s.session_id !== sessionId) return null;
    const i = list.findIndex((x) => x.id === s.id);
    return i < 0 ? [...list, s] : list.map((x) => (x.id === s.id ? s : x));
  }
  if (event.type === "schedule.deleted") {
    const d = event.data as { schedule_id: string; session_id: string };
    if (d.session_id !== sessionId) return null;
    return list.filter((x) => x.id !== d.schedule_id);
  }
  return null;
}

/** No condition, or a gate checked on each slot (if), or a poll that fires once (until). */
export type ConditionMode = "none" | "if" | "until";
export type ConditionKind = "run" | "code";

/** The condition of a schedule request, or a problem to show. */
export function buildCondition(kind: ConditionKind, text: string, is?: string): ScheduleCondition | string {
  const v = text.trim();
  if (!v) return kind === "run" ? "Write the check command." : "Write the check program.";
  if (kind === "code") return { code: v };
  const want = is?.trim();
  return want ? { run: v, is: want } : { run: v };
}

/** "until `cmd` passes", "if the code check passes", or "". */
export function describeCondition(s: Pick<Schedule, "if" | "until">): string {
  const c = s.until ?? s.if;
  if (!c) return "";
  const what = c.run ? `\`${c.run}\`${c.is ? ` prints ${c.is}` : c.matches ? ` matches ${c.matches}` : c.changes ? " changes" : " passes"}` : "the code check passes";
  return `${s.until ? "until" : "if"} ${what}`;
}
