// Per-session composer drafts kept in localStorage under `bellu.draft.<sessionId>`.
// Storage failures (quota, unavailable, SecurityError) are swallowed; drafts then
// live in an in-memory map so they still work within the page.

export type DraftStore = Pick<Storage, "getItem" | "setItem" | "removeItem">;

const memory = new Map<string, string>();

export const draftKey = (sessionId: string) => `bellu.draft.${sessionId}`;

function defaultStore(): DraftStore | undefined {
  try {
    return typeof window === "undefined" ? undefined : window.localStorage;
  } catch {
    return undefined;
  }
}

export function loadDraft(sessionId: string, store?: DraftStore): string | undefined {
  const key = draftKey(sessionId);
  try {
    const s = store ?? defaultStore();
    const value = s?.getItem(key);
    if (typeof value === "string") return value;
  } catch {
    // fall through to memory
  }
  return memory.get(key);
}

export function saveDraft(sessionId: string, text: string, store?: DraftStore): void {
  const key = draftKey(sessionId);
  const empty = text.trim() === "";
  if (empty) memory.delete(key);
  try {
    const s = store ?? defaultStore();
    if (!s) throw new Error("no storage");
    if (empty) s.removeItem(key);
    else s.setItem(key, text);
    memory.delete(key);
  } catch {
    if (!empty) memory.set(key, text);
  }
}
