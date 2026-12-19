export const USED_MAX = 200;

/** Adds an id, moving it to the end; keeps at most USED_MAX ids, dropping the oldest. */
export function addUsed(list: readonly string[], id: string): string[] {
  const next = [...list.filter((x) => x !== id), id];
  return next.length > USED_MAX ? next.slice(next.length - USED_MAX) : next;
}

/** Reads the stored set; anything but a JSON string array reads as empty. */
export function parseUsed(raw: string | null): string[] {
  try {
    const v: unknown = JSON.parse(raw ?? "null");
    if (!Array.isArray(v) || !v.every((x) => typeof x === "string")) return [];
    return (v as string[]).reduce<string[]>((acc, id) => addUsed(acc, id), []);
  } catch {
    return [];
  }
}

export function serializeUsed(list: readonly string[]): string {
  return JSON.stringify(list);
}
