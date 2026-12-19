import { parseSelection, serializeSelection, type Selection } from "../../projects/logic/selection";
import { parseSeen, serializeSeen, type Seen } from "../../projects/logic/seen";
import { parseUsed, serializeUsed } from "../../projects/logic/used-set";
export const COLLAPSED_KEY = "bellu.nav.collapsed";
export const SECURITY_OPEN_KEY = "bellu.nav.security-open";
export const PROJECTS_USED_KEY = "bellu.projects.used";
export const PROJECTS_SELECTION_KEY = "bellu.projects.selection";
export const PROJECTS_SEEN_KEY = "bellu.projects.seen";
export const HOME_PROJECT_KEY = "bellu.home.project";


type Store = Pick<Storage, "getItem" | "setItem">;

function defaultStore(): Store | undefined {
  try {
    return globalThis.localStorage;
  } catch {
    return undefined;
  }
}

function get(key: string, store: Store | undefined): string | null {
  try {
    return (store ?? defaultStore())?.getItem(key) ?? null;
  } catch {
    return null;
  }
}

function set(key: string, value: string, store: Store | undefined): void {
  try {
    (store ?? defaultStore())?.setItem(key, value);
  } catch {
    /* storage unavailable or full */
  }
}

export const readCollapsed = (store?: Store): boolean => get(COLLAPSED_KEY, store) === "1";
export const writeCollapsed = (v: boolean, store?: Store): void => set(COLLAPSED_KEY, v ? "1" : "0", store);

export const readSecurityOpen = (store?: Store): boolean => get(SECURITY_OPEN_KEY, store) === "1";
export const writeSecurityOpen = (v: boolean, store?: Store): void => set(SECURITY_OPEN_KEY, v ? "1" : "0", store);

/** Selected project key; empty means all projects. */
export const readHomeProject = (store?: Store): string => get(HOME_PROJECT_KEY, store) ?? "";
export const writeHomeProject = (key: string, store?: Store): void => set(HOME_PROJECT_KEY, key, store);

/** Project ids this browser has used, oldest first. */
export const readUsedProjects = (store?: Store): string[] => parseUsed(get(PROJECTS_USED_KEY, store));
export const writeUsedProjects = (ids: readonly string[], store?: Store): void =>
  set(PROJECTS_USED_KEY, serializeUsed(ids), store);
export const readSelection = (fallbackProjectId = "", store?: Store): Selection =>
  parseSelection(get(PROJECTS_SELECTION_KEY, store), fallbackProjectId);
export const writeSelection = (sel: Selection, store?: Store): void =>
  set(PROJECTS_SELECTION_KEY, serializeSelection(sel), store);
export const readSeen = (store?: Store): Seen => parseSeen(get(PROJECTS_SEEN_KEY, store));
export const writeSeen = (seen: Seen, store?: Store): void => set(PROJECTS_SEEN_KEY, serializeSeen(seen), store);
