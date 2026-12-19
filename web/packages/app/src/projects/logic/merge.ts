import type { ProjectInfo, SessionInfo } from "@bellucode/client";
import type { ProjectEntry } from "../../shell/logic/projects";
import { projectHue } from "./palette";

/**
 * One entry per server project, in the server's order. Names come from the server. Sessions of a project the
 * server does not list are ignored. `lastActivity` is the later of `last_used` and the newest session update.
 */
export function mergeProjects(
  server: readonly ProjectInfo[],
  sessions: readonly Pick<SessionInfo, "project_id" | "time_updated">[],
): ProjectEntry[] {
  const stats = new Map<string, { count: number; newest: number }>();
  for (const s of sessions) {
    const st = stats.get(s.project_id) ?? { count: 0, newest: 0 };
    st.count++;
    st.newest = Math.max(st.newest, s.time_updated);
    stats.set(s.project_id, st);
  }
  const seen = new Set<string>();
  const out: ProjectEntry[] = [];
  for (const p of server) {
    if (seen.has(p.id)) continue;
    seen.add(p.id);
    const st = stats.get(p.id) ?? { count: 0, newest: 0 };
    out.push({
      key: p.id,
      name: p.name,
      root: p.root,
      color: p.color,
      hue: projectHue(p),
      lastUsed: p.last_used,
      lastActivity: Math.max(p.last_used, st.newest),
      current: p.current,
      git: p.git,
      missing: p.missing === true,
      sessionCount: st.count,
    });
  }
  return out;
}
