/** localStorage key of the per-project engine choice of the Scanners page. */
export const STORAGE_KEY = "security-scanners.engines";

/** Engines checked per project path. A path that is missing has never been changed: every engine runs. */
export type Choice = Record<string, string[]>;

export interface ChoiceStorage {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
}

/** Reads the saved choice; anything unreadable counts as no choice. */
export function readChoice(storage: ChoiceStorage | undefined): Choice {
  try {
    const raw = storage?.getItem(STORAGE_KEY);
    if (!raw) return {};
    const parsed: unknown = JSON.parse(raw);
    if (typeof parsed !== "object" || parsed === null) return {};
    const out: Choice = {};
    for (const [path, value] of Object.entries(parsed as Record<string, unknown>)) {
      if (Array.isArray(value) && value.every((v) => typeof v === "string")) out[path] = value as string[];
    }
    return out;
  } catch {
    return {};
  }
}

export function defaultStorage(): ChoiceStorage | undefined {
  try {
    return globalThis.localStorage;
  } catch {
    return undefined;
  }
}

/**
 * The engines saved for one project path, or undefined when the user never changed them (every engine runs).
 * Auto-scan sends this choice so it runs what the Scanners page shows.
 */
export function savedEngines(path: string, storage: ChoiceStorage | undefined = defaultStorage()): readonly string[] | undefined {
  const stored = readChoice(storage)[path];
  return stored && stored.length > 0 ? stored : undefined;
}
