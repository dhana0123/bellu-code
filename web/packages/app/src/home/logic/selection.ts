import type { SessionInfo } from "@bellucode/client";

/** Selecting the selected project again clears the filter (undefined = all projects). */
export function toggleProject(selected: string | undefined, key: string): string | undefined {
  return selected === key ? undefined : key;
}

/** Sessions of the selected project, or all sessions when none is selected. Order is preserved. */
export function filterByProject<T extends Pick<SessionInfo, "project_id">>(
  sessions: readonly T[],
  selected: string | undefined,
): T[] {
  return selected === undefined ? [...sessions] : sessions.filter((s) => s.project_id === selected);
}

/** A stored key that no longer matches any project is dropped. */
export function validSelection(stored: string | undefined, keys: Iterable<string>): string | undefined {
  if (stored === undefined) return undefined;
  for (const k of keys) if (k === stored) return stored;
  return undefined;
}
