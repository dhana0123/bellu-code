/** Per project, the epoch milliseconds up to which the user has seen its sessions. */
export type Seen = Readonly<Record<string, number>>;

export function parseSeen(raw: string | null): Seen {
  try {
    const v: unknown = JSON.parse(raw ?? "null");
    if (!v || typeof v !== "object" || Array.isArray(v)) return {};
    const out: Record<string, number> = {};
    for (const [k, t] of Object.entries(v)) if (typeof t === "number" && Number.isFinite(t)) out[k] = t;
    return out;
  } catch {
    return {};
  }
}

export function serializeSeen(seen: Seen): string {
  return JSON.stringify(seen);
}

/** Sessions of the project updated after its marker; a project without a marker has none. */
export function unreadCount(
  sessions: readonly { project_id: string; time_updated: number }[],
  seen: Seen,
  projectId: string,
): number {
  const marker = seen[projectId];
  if (marker === undefined) return 0;
  return sessions.filter((s) => s.project_id === projectId && s.time_updated > marker).length;
}

/** Sets the marker to `now`; a marker never decreases. */
export function markSeen(seen: Seen, projectId: string, now: number): Seen {
  return { ...seen, [projectId]: Math.max(seen[projectId] ?? now, now) };
}

/** Sets a marker to `now` for each project that has none. */
export function initMarkers(seen: Seen, projectIds: readonly string[], now: number): Seen {
  const next: Record<string, number> = { ...seen };
  for (const id of projectIds) if (next[id] === undefined) next[id] = now;
  return next;
}
