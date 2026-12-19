import type { ProjectEntry } from "../../shell/logic/projects";
import { classifyQuery } from "../logic/path";

export type Step = { kind: "projects" } | { kind: "worktrees"; projectId: string };

export interface PickerState {
  step: Step;
  query: string;
  othersOpen: boolean;
}

export type PickerEvent =
  | { type: "query"; value: string }
  | { type: "toggleOthers" }
  | { type: "drill"; projectId: string }
  | { type: "back" }
  | { type: "reset" };

export type Row =
  | { kind: "add-path"; path: string }
  | { kind: "project"; project: ProjectEntry; canDrill: boolean; disabled: boolean }
  | { kind: "others"; count: number; open: boolean }
  | { kind: "action"; id: "add-project" | "new-project" };

export const MAX_RECENTS = 8;

export const initialPickerState: PickerState = { step: { kind: "projects" }, query: "", othersOpen: false };

export function reduce(s: PickerState, e: PickerEvent): PickerState {
  switch (e.type) {
    case "query":
      return { ...s, query: e.value };
    case "toggleOthers":
      return { ...s, othersOpen: !s.othersOpen };
    case "drill":
      return { ...s, step: { kind: "worktrees", projectId: e.projectId } };
    case "back":
      return s.step.kind === "worktrees" ? { ...s, step: { kind: "projects" } } : s;
    case "reset":
      return initialPickerState;
  }
}

function matches(p: ProjectEntry, needle: string): boolean {
  return p.name.toLowerCase().includes(needle) || p.root.toLowerCase().includes(needle);
}

function projectRow(project: ProjectEntry): Row {
  return { kind: "project", project, canDrill: project.git && !project.missing, disabled: project.missing };
}

/**
 * Rows of the projects step: an `add-path` row when the query is a path, recent (used) projects by `lastUsed`
 * descending, the `others` row with its projects when open, then the two actions. A non-empty query filters by
 * name or root (case-insensitive), lifts the recents cap and opens the others group.
 */
export function pickerRows(s: PickerState, projects: readonly ProjectEntry[], used: readonly string[]): Row[] {
  const rows: Row[] = [];
  const q = classifyQuery(s.query);
  const searching = s.query.trim() !== "";
  if (q.kind === "path") rows.push({ kind: "add-path", path: q.path });

  const needle = s.query.trim().toLowerCase();
  const usedSet = new Set(used);
  const seen = new Set<string>();
  const listed: ProjectEntry[] = [];
  for (const p of projects) {
    if (seen.has(p.key)) continue;
    seen.add(p.key);
    if (searching && !matches(p, needle)) continue;
    listed.push(p);
  }

  const recents = listed.filter((p) => usedSet.has(p.key)).sort((a, b) => b.lastUsed - a.lastUsed);
  const others = listed.filter((p) => !usedSet.has(p.key));

  for (const p of searching ? recents : recents.slice(0, MAX_RECENTS)) rows.push(projectRow(p));

  if (others.length > 0) {
    const open = searching || s.othersOpen;
    rows.push({ kind: "others", count: others.length, open });
    if (open) for (const p of others) rows.push(projectRow(p));
  }

  rows.push({ kind: "action", id: "add-project" }, { kind: "action", id: "new-project" });
  return rows;
}
