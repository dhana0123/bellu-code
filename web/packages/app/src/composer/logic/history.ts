export const HISTORY_KEY = "bellu.prompt-history";
export const HISTORY_MAX = 100;

export type HistoryStore = Pick<Storage, "getItem" | "setItem">;

/** `index === entries.length` and `stash === null` mean "not browsing". */
export interface HistoryState {
  entries: string[];
  index: number;
  stash: string | null;
}

export interface HistoryStep {
  state: HistoryState;
  text: string;
}

export function initialState(entries: string[] = []): HistoryState {
  return { entries, index: entries.length, stash: null };
}

export function pushEntry(entries: string[], text: string): string[] {
  if (text === "" || entries[entries.length - 1] === text) return entries;
  return [...entries, text].slice(-HISTORY_MAX);
}

export function step(state: HistoryState, dir: "up" | "down", draft: string): HistoryStep {
  const { entries } = state;
  if (dir === "up") {
    if (entries.length === 0) return { state, text: draft };
    const browsing = state.stash !== null;
    const index = browsing ? Math.max(0, state.index - 1) : entries.length - 1;
    return { state: { entries, index, stash: browsing ? state.stash : draft }, text: entries[index] };
  }
  if (state.stash === null) return { state, text: draft };
  if (state.index + 1 >= entries.length) {
    return { state: { entries, index: entries.length, stash: null }, text: state.stash };
  }
  const index = state.index + 1;
  return { state: { entries, index, stash: state.stash }, text: entries[index] };
}

function defaultStore(): HistoryStore | undefined {
  try {
    return globalThis.localStorage;
  } catch {
    return undefined;
  }
}

function load(store: HistoryStore | undefined): string[] {
  try {
    const raw = store?.getItem(HISTORY_KEY);
    if (!raw) return [];
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    return parsed.filter((x): x is string => typeof x === "string").slice(-HISTORY_MAX);
  } catch {
    return [];
  }
}

export function createHistory(store: HistoryStore | undefined = defaultStore()) {
  let entries = load(store);
  let state = initialState(entries);
  return {
    entries: () => entries,
    state: () => state,
    push(text: string) {
      entries = pushEntry(entries, text);
      state = initialState(entries);
      try {
        store?.setItem(HISTORY_KEY, JSON.stringify(entries));
      } catch {
        // storage unavailable or full: keep the in-memory copy
      }
    },
    /** Moves through history, keeping internal state; returns the text to show. */
    step(dir: "up" | "down", draft: string): string {
      const next = step(state, dir, draft);
      state = next.state;
      return next.text;
    },
    reset() {
      state = initialState(entries);
    },
  };
}
