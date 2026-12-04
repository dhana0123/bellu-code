/** Loading budget; past it the view shows the error state with a timeout label. */
export const LOAD_TIMEOUT_MS = 30_000

export type LoadState =
  | { readonly status: "idle" }
  | { readonly status: "loading" }
  | { readonly status: "error"; readonly message?: string }
  | { readonly status: "timeout" }

export type LoadEvent =
  | { readonly type: "load" }
  | { readonly type: "succeeded" }
  | { readonly type: "failed"; readonly message?: string }
  | { readonly type: "timed.out" }
  | { readonly type: "retry" }

export type LoadEffect =
  /** Issue the request. Emitted once per accepted `load` or `retry`. */
  | { readonly type: "request" }
  | { readonly type: "timer.start" }
  | { readonly type: "timer.stop" }

export type LoadTransition = { readonly state: LoadState; readonly effects: readonly LoadEffect[] }

export const loadIdle: LoadState = { status: "idle" }

const stay = (state: LoadState): LoadTransition => ({ state, effects: [] })
const begin = (): LoadTransition => ({
  state: { status: "loading" },
  effects: [{ type: "timer.stop" }, { type: "request" }, { type: "timer.start" }],
})

/**
 * Pure lifecycle of a request shown to the user. `retry` is accepted only from error or timeout, so one activation
 * re-issues the request once even when the button is pressed again while loading. Late results after a timeout are
 * ignored.
 */
export function transitionLoad(state: LoadState, event: LoadEvent): LoadTransition {
  switch (event.type) {
    case "load":
      return state.status === "idle" ? begin() : stay(state)
    case "retry":
      return state.status === "error" || state.status === "timeout" ? begin() : stay(state)
    case "succeeded":
      return state.status === "loading" ? { state: loadIdle, effects: [{ type: "timer.stop" }] } : stay(state)
    case "failed":
      return state.status === "loading"
        ? { state: { status: "error", message: event.message }, effects: [{ type: "timer.stop" }] }
        : stay(state)
    case "timed.out":
      return state.status === "loading"
        ? { state: { status: "timeout" }, effects: [{ type: "timer.stop" }] }
        : stay(state)
  }
}
