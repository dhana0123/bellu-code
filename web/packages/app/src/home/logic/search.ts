import type { SessionInfo } from "@bellucode/client";
import type { ProjectEntry } from "../../shell/logic/projects";

type Searchable = Pick<SessionInfo, "id" | "title" | "project_id" | "time_updated">;

/**
 * Sessions in scope whose title or project name contains the trimmed query (case-insensitive),
 * newest first (ties by id). An empty query lists every session in scope.
 */
export function searchSessions<T extends Searchable>(
  sessions: readonly T[],
  query: string,
  projects: ReadonlyMap<string, ProjectEntry>,
  scope?: string,
): T[] {
  const q = query.trim().toLowerCase();
  const out: T[] = [];
  for (const s of sessions) {
    if (scope !== undefined && s.project_id !== scope) continue;
    if (q !== "") {
      const title = (s.title ?? "").toLowerCase();
      const name = (projects.get(s.project_id)?.name ?? "").toLowerCase();
      if (!title.includes(q) && !name.includes(q)) continue;
    }
    out.push(s);
  }
  return out.sort((a, b) => b.time_updated - a.time_updated || (a.id < b.id ? -1 : a.id > b.id ? 1 : 0));
}

/** Move the active index by one with wrap-around. -1 means nothing active. Returns -1 for an empty list. */
export function moveActive(active: number, count: number, dir: "down" | "up"): number {
  if (count <= 0) return -1;
  if (active < 0 || active >= count) return dir === "down" ? 0 : count - 1;
  return dir === "down" ? (active + 1) % count : (active - 1 + count) % count;
}
