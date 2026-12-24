import { SEVERITIES, type Finding, type Severity, type Status } from "./model";

export type GroupBy = "status" | "severity" | "none";

/** Status groups in work order: active work first, closed last. */
export const STATUS_ORDER: readonly Status[] = ["in_progress", "open", "accepted_risk", "ignored", "completed", "resolved"];

export const STATUS_LABEL: Record<Status, string> = {
  open: "Open",
  in_progress: "In progress",
  resolved: "Resolved",
  ignored: "Ignored",
  accepted_risk: "Accepted risk",
  completed: "Completed",
};

export const SEVERITY_LABEL: Record<Severity, string> = {
  critical: "Critical",
  high: "High",
  medium: "Medium",
  low: "Low",
  info: "Info",
};

export interface Group {
  key: string;
  label: string;
  /** Set for status groups, for the header icon. */
  status?: Status;
  /** Set for severity groups, for the header icon. */
  severity?: Severity;
  rows: Finding[];
}

/**
 * Splits rows into groups, keeping the row order inside each group. Empty groups are left out; a status or severity
 * the screen does not know goes to a trailing "Other" group. `none` gives one group with every row.
 */
export function groupRows(rows: readonly Finding[], by: GroupBy): Group[] {
  if (by === "none") return rows.length > 0 ? [{ key: "all", label: "All findings", rows: [...rows] }] : [];
  const order: readonly string[] = by === "status" ? STATUS_ORDER : SEVERITIES;
  const buckets = new Map<string, Finding[]>();
  const other: Finding[] = [];
  for (const row of rows) {
    const key = by === "status" ? row.status : row.severity;
    if (!order.includes(key)) {
      other.push(row);
      continue;
    }
    const list = buckets.get(key) ?? [];
    list.push(row);
    buckets.set(key, list);
  }
  const groups: Group[] = [];
  for (const key of order) {
    const list = buckets.get(key);
    if (!list) continue;
    groups.push(
      by === "status"
        ? { key, label: STATUS_LABEL[key as Status], status: key as Status, rows: list }
        : { key, label: SEVERITY_LABEL[key as Severity], severity: key as Severity, rows: list },
    );
  }
  if (other.length > 0) groups.push({ key: "other", label: "Other", rows: other });
  return groups;
}

/** Short display id such as `F-D07691`: the first six letters or digits of the id after any `prefix_`. */
export function shortId(id: string): string {
  const tail = id.includes("_") ? id.slice(id.indexOf("_") + 1) : id;
  const chars = tail.replace(/[^a-zA-Z0-9]/g, "").slice(0, 6).toUpperCase();
  return `F-${chars || "?"}`;
}

/** Compact age such as `now`, `5m`, `3h`, `4d`, `1w`, `2mo`, `1y`; empty for an unreadable time. */
export function shortAge(iso: string, now: number = Date.now()): string {
  const at = Date.parse(iso);
  if (!Number.isFinite(at)) return "";
  const min = Math.floor(Math.max(0, now - at) / 60_000);
  if (min < 1) return "now";
  if (min < 60) return `${min}m`;
  const hours = Math.floor(min / 60);
  if (hours < 24) return `${hours}h`;
  const days = Math.floor(hours / 24);
  if (days < 7) return `${days}d`;
  if (days < 30) return `${Math.floor(days / 7)}w`;
  if (days < 365) return `${Math.floor(days / 30)}mo`;
  return `${Math.floor(days / 365)}y`;
}

const GROUP_KEY = "bellu.findings.groupBy";
const GROUP_VALUES: readonly GroupBy[] = ["status", "severity", "none"];

/** The saved grouping, or `status` when none is saved or storage is unavailable. */
export function readGroupBy(): GroupBy {
  try {
    const value = globalThis.localStorage?.getItem(GROUP_KEY);
    return GROUP_VALUES.includes(value as GroupBy) ? (value as GroupBy) : "status";
  } catch {
    return "status";
  }
}

export function writeGroupBy(value: GroupBy): void {
  try {
    globalThis.localStorage?.setItem(GROUP_KEY, value);
  } catch {
    // Storage can be full or blocked; the choice then lasts for this page only.
  }
}
