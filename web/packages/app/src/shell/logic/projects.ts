import type { SessionInfo } from "@bellucode/client";

export const TILE_HUES = ["orange", "yellow", "cyan", "green", "red", "pink", "blue", "purple", "grey"] as const;
export type TileHue = (typeof TILE_HUES)[number];

export interface ProjectEntry {
  key: string;
  name: string;
  hue: TileHue;
  lastActivity: number;
}

/** Stable hue for a project key (32-bit FNV-1a). */
export function tileHue(key: string): TileHue {
  let h = 0x811c9dc5;
  for (let i = 0; i < key.length; i++) h = Math.imul(h ^ key.charCodeAt(i), 0x01000193) >>> 0;
  return TILE_HUES[h % TILE_HUES.length];
}

/**
 * One entry per distinct project_id, most recently active first (ties by key).
 * Name: mapped name, else "Current project" for defaultKey, else the first 8 characters of the key.
 */
export function deriveProjects(
  sessions: readonly Pick<SessionInfo, "project_id" | "time_updated">[],
  names: ReadonlyMap<string, string> = new Map(),
  defaultKey?: string,
): ProjectEntry[] {
  const last = new Map<string, number>();
  for (const s of sessions) {
    const prev = last.get(s.project_id);
    if (prev === undefined || s.time_updated > prev) last.set(s.project_id, s.time_updated);
  }
  const out: ProjectEntry[] = [];
  for (const [key, lastActivity] of last) {
    const name = names.get(key) ?? (key === defaultKey ? "Current project" : key.slice(0, 8));
    out.push({ key, name, hue: tileHue(key), lastActivity });
  }
  return out.sort((a, b) => b.lastActivity - a.lastActivity || (a.key < b.key ? -1 : a.key > b.key ? 1 : 0));
}
