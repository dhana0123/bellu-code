import { createContext, useContext } from "solid-js";

/**
 * Open or closed state the user chose for timeline rows, keyed by part id (Req 10.14).
 * One memory lives per mounted session view, so a row keeps the user's choice when the
 * render window unmounts and remounts it. Rows with no entry use their Details setting.
 */
export interface ExpansionMemory {
  get(id: string): boolean | undefined;
  set(id: string, open: boolean): void;
  /** Forget every choice, for example when the view switches to another session. */
  clear(): void;
}

export function createExpansionMemory(): ExpansionMemory {
  const open = new Map<string, boolean>();
  return {
    get: (id) => open.get(id),
    set: (id, value) => void open.set(id, value),
    clear: () => open.clear(),
  };
}

/** Provided by the Timeline for its session view; undefined outside a Timeline. */
export const ExpansionContext = createContext<ExpansionMemory>();

export const useExpansion = (): ExpansionMemory | undefined => useContext(ExpansionContext);
