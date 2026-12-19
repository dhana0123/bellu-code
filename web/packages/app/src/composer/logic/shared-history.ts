import { createHistory } from "./history";

let shared: ReturnType<typeof createHistory> | undefined;

/** One prompt history per browser profile, shared by every composer. */
export function sharedHistory() {
  return (shared ??= createHistory());
}

/** Drops the cached instance so the next call reloads from storage. For tests. */
export function resetSharedHistory() {
  shared = undefined;
}
