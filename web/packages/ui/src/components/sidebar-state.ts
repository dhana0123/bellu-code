export const SIDEBAR_STORAGE_KEY = "bellu.nav.collapsed"

/** Pure toggle of the collapsed flag. */
export function toggleCollapsed(state: boolean): boolean {
  return !state
}

function store(): Storage | undefined {
  try {
    return globalThis.localStorage
  } catch {
    return undefined
  }
}

/** Reads the stored collapsed flag; false when missing or storage is unavailable. */
export function readCollapsed(storage: Storage | undefined = store()): boolean {
  try {
    return storage?.getItem(SIDEBAR_STORAGE_KEY) === "1"
  } catch {
    return false
  }
}

export function writeCollapsed(collapsed: boolean, storage: Storage | undefined = store()): void {
  try {
    storage?.setItem(SIDEBAR_STORAGE_KEY, collapsed ? "1" : "0")
  } catch {
    // storage may be full or blocked; the in-memory state still works
  }
}
