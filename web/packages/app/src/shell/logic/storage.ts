export const COLLAPSED_KEY = "bellu.nav.collapsed";
export const SECURITY_OPEN_KEY = "bellu.nav.security-open";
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
