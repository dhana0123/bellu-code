import type { SessionInfo } from "@bellucode/client";
import type { ProjectEntry } from "./projects";

/** How the sidebar orders projects. */
export type ProjectOrder = "recent" | "name";

/** What the user chose for the sidebar's project list; all fields are optional so old stored values still load. */
export interface ProjectView {
  /** Project keys whose sessions are folded away */
  collapsed: string[];
  /** Project keys left out of the sidebar */
  hidden: string[];
  /** Session ids closed from the sidebar. Only the sidebar hides them; the sessions are not deleted. */
  hiddenSessions: string[];
  order: ProjectOrder;
}
export const DEFAULT_VIEW: ProjectView = { collapsed: [], hidden: [], hiddenSessions: [], order: "recent" };
export const PROJECT_VIEW_KEY = "bellu.nav.projects";

const strings = (v: unknown): string[] => (Array.isArray(v) ? v.filter((x): x is string => typeof x === "string") : []);
export function parseView(raw: string | null): ProjectView {
  try {
    const v = JSON.parse(raw ?? "null") as Partial<ProjectView> | null;
    if (!v || typeof v !== "object") return DEFAULT_VIEW;
    return {
      collapsed: strings(v.collapsed),
      hidden: strings(v.hidden),
      hiddenSessions: strings(v.hiddenSessions),
      order: v.order === "name" ? "name" : "recent",
    };
  } catch {
    return DEFAULT_VIEW;
  }
}
export function readView(): ProjectView {
  try {
    return parseView(globalThis.localStorage?.getItem(PROJECT_VIEW_KEY) ?? null);
  } catch {
    return DEFAULT_VIEW;
  }
}
export function writeView(view: ProjectView): void {
  try {
    globalThis.localStorage?.setItem(PROJECT_VIEW_KEY, JSON.stringify(view));
  } catch {
    /* storage unavailable */
  }
}

/** Adds or removes `key` from a set kept as a list, returning a new list. */
export function toggleIn(list: readonly string[], key: string, on: boolean): string[] {
  const rest = list.filter((k) => k !== key);
  return on ? [...rest, key] : rest;
}

/** Most recently active first (`lastActivity` descending), ties by key. */
export function sortRecent(projects: readonly ProjectEntry[]): ProjectEntry[] {
  return [...projects].sort((a, b) => b.lastActivity - a.lastActivity || (a.key < b.key ? -1 : a.key > b.key ? 1 : 0));
}

export interface ProjectGroup {
  project: ProjectEntry;
  collapsed: boolean;
  /** Sessions shown under the project: all of them when open, only the current one when collapsed */
  sessions: SessionInfo[];
  /** Sessions in the project that the sidebar lists (closed ones left out), shown or not */
  total: number;
}

/**
 * The sidebar's project groups, in the chosen order: hidden projects are left out, unless the current session belongs to one
 * (the selection must stay reachable). A collapsed project keeps showing the current session. Sessions closed from the
 * sidebar are left out everywhere in it.
 */
export function projectGroups(
  projects: readonly ProjectEntry[],
  sessions: readonly SessionInfo[],
  view: ProjectView,
  currentId: string | null,
): ProjectGroup[] {
  const byProject = new Map<string, SessionInfo[]>();
  const closed = new Set(view.hiddenSessions);
  for (const s of sessions) {
    if (closed.has(s.id)) continue;
    const list = byProject.get(s.project_id) ?? [];
    list.push(s);
    byProject.set(s.project_id, list);
  }
  const hidden = new Set(view.hidden);
  const collapsed = new Set(view.collapsed);
  const ordered = view.order === "name" ? [...projects].sort((a, b) => a.name.localeCompare(b.name)) : sortRecent(projects);
  const out: ProjectGroup[] = [];
  for (const project of ordered) {
    const all = byProject.get(project.key) ?? [];
    const current = all.filter((s) => s.id === currentId);
    if (hidden.has(project.key) && current.length === 0) continue;
    const isCollapsed = collapsed.has(project.key);
    out.push({ project, collapsed: isCollapsed, sessions: isCollapsed ? current : all, total: all.length });
  }
  return out;
}
