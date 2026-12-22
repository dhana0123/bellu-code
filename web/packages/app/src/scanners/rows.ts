import type { ScanRoot } from "@bellucode/client";
import type { ProjectEntry } from "../shell/logic/projects";

/** One line of the Scanners list: a project (with its scan root, if any) or an unmatched scan root. */
export type Row =
  | { kind: "project"; project: ProjectEntry; root?: ScanRoot }
  | { kind: "folder"; root: ScanRoot };

/**
 * Pairs each project with the scan root whose `path` equals the project `root`.
 * Project rows keep the input order and come first; roots matching no project follow as folder rows.
 * Scan root paths are unique on the server; when two roots share a path the first one is attached.
 */
export function joinRows(projects: readonly ProjectEntry[], roots: readonly ScanRoot[]): Row[] {
  const byPath = new Map<string, ScanRoot>();
  for (const r of roots) if (!byPath.has(r.path)) byPath.set(r.path, r);
  const used = new Set<string>();
  const rows: Row[] = projects.map((project) => {
    const root = byPath.get(project.root);
    if (root) used.add(root.path);
    return { kind: "project", project, root };
  });
  for (const root of roots) if (!used.has(root.path)) rows.push({ kind: "folder", root });
  return rows;
}

export type RowStatus = "never" | "queued" | "running" | "done" | "failed";

export const STATUS_LABEL: Record<RowStatus, string> = {
  never: "Never scanned",
  queued: "Queued",
  running: "Running",
  done: "Done",
  failed: "Failed",
};

const SEVERITY_ORDER = ["critical", "high", "medium", "low", "info"] as const;

export interface SeverityChip {
  severity: string;
  count: number;
}

export interface RowSummary {
  status: RowStatus;
  label: string;
  /** ISO time of the last scan: `endedAt`, else `startedAt`; only for done and failed. */
  lastScanAt?: string;
  /** Error text of a failed scan. */
  error?: string;
  /** Sum of all severity counts. */
  total: number;
  /** Severities with a count above zero, most severe first. */
  chips: SeverityChip[];
  /** Whole percent 0..100, only while running. */
  percent?: number;
  partial: boolean;
}

function statusOf(raw: string | undefined): RowStatus {
  switch (raw) {
    case "queued":
    case "running":
    case "failed":
      return raw;
    case "succeeded":
    case "done":
      return "done";
    default:
      return "never";
  }
}

const count = (n: unknown): number => (typeof n === "number" && Number.isFinite(n) && n > 0 ? n : 0);

/** Derives what a row shows from its scan root. A missing root reads as "Never scanned". */
export function rowSummary(root: ScanRoot | undefined): RowSummary {
  const status = statusOf(root?.status);
  const sev = root?.severity ?? {};
  const chips = Object.entries(sev)
    .map(([severity, n]) => ({ severity, count: count(n) }))
    .filter((c) => c.count > 0)
    .sort((a, b) => rank(a.severity) - rank(b.severity));
  const finished = status === "done" || status === "failed";
  const percent =
    status === "running" && typeof root?.percent === "number" && Number.isFinite(root.percent)
      ? Math.min(100, Math.max(0, Math.round(root.percent)))
      : undefined;
  return {
    status,
    label: STATUS_LABEL[status],
    lastScanAt: finished ? root?.endedAt || root?.startedAt || undefined : undefined,
    error: status === "failed" ? failureText(root?.error) : undefined,
    total: Object.values(sev).reduce<number>((sum, n) => sum + count(n), 0),
    chips,
    percent,
    partial: root?.partial === true,
  };
}

function rank(severity: string): number {
  const i = (SEVERITY_ORDER as readonly string[]).indexOf(severity);
  return i < 0 ? SEVERITY_ORDER.length : i;
}

/** Folder of the project worked on most recently (newest session activity); undefined when none has any. */
export function lastWorkedPath(rows: readonly Row[]): string | undefined {
  let best: { path: string; at: number } | undefined;
  for (const row of rows) {
    if (row.kind !== "project" || row.project.lastActivity <= 0) continue;
    if (!best || row.project.lastActivity > best.at) best = { path: row.project.root, at: row.project.lastActivity };
  }
  return best?.path;
}

/** The server marks a scan "restarted" when Bellu Code stopped while it ran (app closed or restarted). */
function failureText(error: string | undefined): string | undefined {
  if (!error) return undefined;
  if (error === "restarted") return "Stopped because Bellu Code closed or restarted during the scan. Scan again.";
  return error;
}
