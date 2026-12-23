/** Pure parts of the Search modal: matching, ranking, grouping and keyboard movement. */

export type Tab = "all" | "projects" | "sessions" | "files";
export const TABS: readonly Tab[] = ["all", "projects", "sessions", "files"];
export const TAB_LABELS: Record<Tab, string> = { all: "All", projects: "Projects", sessions: "Sessions", files: "Files" };

/** Tabs on offer: Files only inside a session, where there is a folder to search. */
export function tabsFor(inSession: boolean): readonly Tab[] {
  return inSession ? TABS : TABS.filter((t) => t !== "files");
}

/** Rows per group: the All tab shows a short list, a single-kind tab a long one. */
export const LIMITS = { all: 8, tab: 50 } as const;

export const NO_SESSION_MESSAGE = "Open a session to search its files";
export const FILE_ERROR_MESSAGE = "Could not search files";

export interface SessionItem {
  kind: "session";
  id: string;
  title: string;
  project: string;
  updated: number;
}
export interface ProjectItem {
  kind: "project";
  key: string;
  name: string;
  root: string;
  updated: number;
}
export interface FileItem {
  kind: "file";
  path: string;
}
export interface ActionItem {
  kind: "action";
  id: string;
  label: string;
  keywords: readonly string[];
  shortcut?: readonly string[];
  run: () => void;
}
export type Item = ProjectItem | SessionItem | FileItem | ActionItem;

export type GroupKey = "projects" | "sessions" | "files" | "actions";
export interface Group {
  key: GroupKey;
  label: string;
  items: Item[];
  loading?: boolean;
  message?: string;
}

/** File search state. Null when no session is open. */
export type FileState = { paths: readonly string[]; loading: boolean; error: boolean } | null;

/** Lower-cased words of the query; empty for a blank query. */
export function words(query: string): string[] {
  return query.toLowerCase().split(/\s+/).filter((w) => w !== "");
}

/** True when every word occurs in one of the fields, ignoring case. */
export function matchWords(ws: readonly string[], fields: readonly string[]): boolean {
  const hay = fields.map((f) => f.toLowerCase());
  return ws.every((w) => hay.some((f) => f.includes(w)));
}

const newestFirst = (a: SessionItem, b: SessionItem) => b.updated - a.updated || a.id.localeCompare(b.id);

/** Sessions matching every word, title-prefix matches first, then newest first, at most `limit`. */
export function rankSessions(all: readonly SessionItem[], query: string, limit: number): SessionItem[] {
  const ws = words(query);
  if (ws.length === 0) return [...all].sort(newestFirst).slice(0, limit);
  const prefix = query.trim().toLowerCase();
  const hits = all.filter((s) => matchWords(ws, [s.title, s.project]));
  const starts = (s: SessionItem) => s.title.toLowerCase().startsWith(prefix);
  return hits
    .sort((a, b) => Number(starts(b)) - Number(starts(a)) || newestFirst(a, b))
    .slice(0, limit);
}

/** Projects matching every word in the name or folder, name-prefix matches first, then most recently used. */
export function rankProjects(all: readonly ProjectItem[], query: string, limit: number): ProjectItem[] {
  const ws = words(query);
  const recent = (a: ProjectItem, b: ProjectItem) => b.updated - a.updated || a.name.localeCompare(b.name);
  if (ws.length === 0) return [...all].sort(recent).slice(0, limit);
  const prefix = query.trim().toLowerCase();
  const starts = (p: ProjectItem) => p.name.toLowerCase().startsWith(prefix);
  return all
    .filter((p) => matchWords(ws, [p.name, p.root]))
    .sort((a, b) => Number(starts(b)) - Number(starts(a)) || recent(a, b))
    .slice(0, limit);
}

/** Actions whose label or keywords contain every word; all of them for a blank query. */
export function filterActions(all: readonly ActionItem[], query: string): ActionItem[] {
  const ws = words(query);
  return ws.length === 0 ? [...all] : all.filter((a) => matchWords(ws, [a.label, ...a.keywords]));
}

/** Groups in display order for the tab. A group with no rows and no message is left out. */
export function buildResults(input: {
  tab: Tab;
  query: string;
  projects: readonly ProjectItem[];
  sessions: readonly SessionItem[];
  /** Null outside a session: there are no files to search then. */
  files: FileState;
  actions: readonly ActionItem[];
}): Group[] {
  const { tab, query } = input;
  const limit = tab === "all" ? LIMITS.all : LIMITS.tab;
  const blank = words(query).length === 0;
  const groups: Group[] = [];

  if (tab === "all" || tab === "projects") {
    groups.push({ key: "projects", label: "Projects", items: rankProjects(input.projects, query, limit) });
  }
  if (tab === "all" || tab === "sessions") {
    groups.push({ key: "sessions", label: "Sessions", items: rankSessions(input.sessions, query, limit) });
  }
  if (tab === "all" || tab === "files") {
    const files = input.files;
    if (files === null) {
      if (tab === "files") groups.push({ key: "files", label: "Files", items: [], message: NO_SESSION_MESSAGE });
    } else if (!(tab === "all" && blank)) {
      const items: FileItem[] = files.paths.slice(0, limit).map((path) => ({ kind: "file", path }));
      groups.push({
        key: "files",
        label: "Files",
        items: files.error ? [] : items,
        loading: files.loading,
        message: files.error ? FILE_ERROR_MESSAGE : undefined,
      });
    }
  }
  if (tab === "all") groups.push({ key: "actions", label: "Actions", items: filterActions(input.actions, query) });

  return groups.filter((g) => g.items.length > 0 || g.message !== undefined || (g.key === "files" && g.loading));
}

/** Rows in display order, for the active index. */
export function flatten(groups: readonly Group[]): Item[] {
  return groups.flatMap((g) => g.items);
}

/** Next active index for Up or Down, wrapping at the ends. -1 when there are no rows. */
export function moveActive(index: number, count: number, step: 1 | -1): number {
  if (count <= 0) return -1;
  if (index < 0) return step === 1 ? 0 : count - 1;
  return (((index + step) % count) + count) % count;
}

/** Previous or next of the tabs on offer, wrapping at the ends. */
export function nextTab(tab: Tab, step: 1 | -1, tabs: readonly Tab[] = TABS): Tab {
  const i = Math.max(0, tabs.indexOf(tab));
  return tabs[(i + step + tabs.length) % tabs.length]!;
}

/** Stable key of a row, for ids and comparisons. */
export function itemKey(item: Item): string {
  switch (item.kind) {
    case "project":
      return `p:${item.key}`;
    case "session":
      return `s:${item.id}`;
    case "file":
      return `f:${item.path}`;
    default:
      return `a:${item.id}`;
  }
}

/** File name and folder of a path. */
export function splitPath(path: string): { name: string; folder: string } {
  const i = Math.max(path.lastIndexOf("/"), path.lastIndexOf("\\"));
  return i < 0 ? { name: path, folder: "" } : { name: path.slice(i + 1), folder: path.slice(0, i) };
}
