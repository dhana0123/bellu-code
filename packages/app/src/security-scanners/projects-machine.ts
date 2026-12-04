import type { ScansProjectRoot } from "@bellucode/client/promise"

export type Root = ScansProjectRoot

/** Severities in the order the panel lists them. Counts for any other name follow, sorted. */
export const SEVERITIES = ["critical", "high", "medium", "low", "info"] as const

/** A root is busy while its scan waits or runs. "Scan now" is disabled and a progress indicator shows (Req 34.3). */
export const isBusy = (root: Root) => root.status === "queued" || root.status === "running"

/** Scan modes of a project scan. Diff, staged and baseline scans cover part of the project. */
export const SCAN_MODES = ["full", "incremental", "diff", "staged"] as const
export type ScanMode = (typeof SCAN_MODES)[number]
export type ScanChoice = { mode: ScanMode; ref: string; baseline: string }
export const defaultChoice: ScanChoice = { mode: "full", ref: "", baseline: "" }

/** A diff scan needs a ref. Everything else can start. */
export const choiceValid = (choice: ScanChoice) => choice.mode !== "diff" || choice.ref.trim() !== ""

/** The request body of "Scan now". Always forced. Only the options that apply are sent. */
export function scanBody(path: string, choice: ScanChoice) {
  const ref = choice.ref.trim()
  const baseline = choice.baseline.trim()
  return {
    directory: path,
    force: true,
    ...(choice.mode === "full" ? {} : { mode: choice.mode }),
    ...(choice.mode === "diff" && ref !== "" ? { ref } : {}),
    ...(baseline !== "" ? { baseline } : {}),
  }
}

/** The latest scan listed only part of the project: findings outside it were neither closed nor reported. */
export const isPartial = (root: Root) => root.partial === true

/** "Scan now" needs bellu-scan and an idle root (Req 34.3, 34.6). */
export const canScan = (root: Root, available: boolean) => available && !isBusy(root)

/** Environment roots come from configuration. The server refuses to remove them (Req 34.8). */
export const canRemove = (root: Root) => root.source !== "env"

/** Non-zero severity counts, known severities first. */
export function severityCounts(root: Root): ReadonlyArray<{ severity: string; count: number }> {
  const known: ReadonlyArray<string> = SEVERITIES
  const entries = Object.entries(root.severity).filter(([, count]) => count > 0)
  const rank = (name: string) => (known.includes(name) ? known.indexOf(name) : known.length)
  return entries
    .toSorted(([a], [b]) => rank(a) - rank(b) || a.localeCompare(b))
    .map(([severity, count]) => ({ severity, count }))
}

/** The time to show for the last scan: when it ended, else when it started. */
export const lastRun = (root: Root) => root.endedAt ?? root.startedAt

// Lifecycle of the root list. A load shows a loading line. A poll reloads in the background and keeps the rows. A result
// for another attempt changes nothing.
export type RootsState =
  | { type: "loading"; attempt: number; items: readonly Root[]; available: boolean }
  | { type: "ready"; attempt: number; items: readonly Root[]; available: boolean }
  | { type: "failed"; attempt: number; reason: "unavailable" | "error"; items: readonly Root[]; available: boolean }
  | { type: "disposed" }

export type RootsEvent =
  | { type: "refresh" }
  | { type: "loaded"; attempt: number; items: readonly Root[]; available: boolean }
  | { type: "failed"; attempt: number; reason: "unavailable" | "error" }
  | { type: "disposed" }

export const initial: RootsState = { type: "loading", attempt: 1, items: [], available: false }

export function transition(state: RootsState, event: RootsEvent): RootsState {
  if (state.type === "disposed") return state
  if (event.type === "disposed") return { type: "disposed" }
  if (event.type === "refresh")
    return state.type === "loading"
      ? state
      : { type: "loading", attempt: state.attempt + 1, items: state.items, available: state.available }
  if (state.type !== "loading" || state.attempt !== event.attempt) return state
  if (event.type === "failed")
    return { type: "failed", attempt: state.attempt, reason: event.reason, items: state.items, available: state.available }
  return { type: "ready", attempt: state.attempt, items: event.items, available: event.available }
}

export const selectItems = (state: RootsState) => (state.type === "disposed" ? [] : state.items)
export const selectAvailable = (state: RootsState) => state.type !== "disposed" && state.available
export const selectFirstLoad = (state: RootsState) => state.type === "loading" && state.items.length === 0
export const selectFailure = (state: RootsState) => (state.type === "failed" ? state.reason : undefined)
/** True while any root is queued or running, which keeps the 5 s poll going. */
export const selectPolling = (state: RootsState) => state.type === "ready" && state.items.some(isBusy)

// Lifecycle of the user's actions: scan now, add a root, remove a root. One runs at a time. A rejection shows its
// message inline.
export type RootAction =
  | { name: "scan"; path: string; choice?: ScanChoice }
  | { name: "add"; path: string }
  | { name: "remove"; path: string }

export type RootActionState =
  | { type: "idle" }
  | { type: "busy"; attempt: number; action: RootAction }
  | { type: "done"; attempt: number; action: RootAction["name"] }
  | { type: "rejected"; attempt: number; action: RootAction["name"]; message: string }
  | { type: "disposed" }

export type RootActionEvent =
  | { type: "submit"; action: RootAction }
  | { type: "succeeded"; attempt: number }
  | { type: "rejected"; attempt: number; message: string }
  | { type: "dismiss" }
  | { type: "disposed" }

export const idle: RootActionState = { type: "idle" }

const attemptOf = (state: RootActionState) => (state.type === "idle" || state.type === "disposed" ? 0 : state.attempt)

export function transitionAction(state: RootActionState, event: RootActionEvent): RootActionState {
  if (state.type === "disposed") return state
  if (event.type === "disposed") return { type: "disposed" }
  if (event.type === "submit") return state.type === "busy" ? state : { type: "busy", attempt: attemptOf(state) + 1, action: event.action }
  if (event.type === "dismiss") return state.type === "done" || state.type === "rejected" ? idle : state
  if (state.type !== "busy" || state.attempt !== event.attempt) return state
  if (event.type === "succeeded") return { type: "done", attempt: state.attempt, action: state.action.name }
  return { type: "rejected", attempt: state.attempt, action: state.action.name, message: event.message }
}

export const selectBusy = (state: RootActionState) => state.type === "busy"
export const selectActing = (state: RootActionState, name: RootAction["name"], path: string) =>
  state.type === "busy" && state.action.name === name && state.action.path === path
export const selectMessage = (state: RootActionState) => (state.type === "rejected" ? state.message : undefined)
