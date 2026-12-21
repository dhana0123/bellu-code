import { createSignal } from "solid-js"
import type { SetupStatus } from "./logic"

export type SetupState = { type: "loading" } | { type: "failed" } | { type: "ready"; status: SetupStatus }

/** Local shape of the setup HTTP ops until the generated client provides them. */
export interface SetupApi {
  /** Read only. Must not change server state. */
  status(): Promise<SetupStatus>
  finish(): Promise<unknown>
  skipIntel(): Promise<unknown>
  dismiss(): Promise<unknown>
}

export const LOAD_TIMEOUT_MS = 10_000
export const POLL_MS = 2000

export interface SetupTimers {
  setTimeout(fn: () => void, ms: number): unknown
  clearTimeout(handle: unknown): void
}

export interface SetupOptions {
  timers?: SetupTimers
  loadTimeoutMs?: number
  pollMs?: number
}

export type ActionResult = { ok: true } | { ok: false; error: unknown }

const defaultTimers: SetupTimers = {
  setTimeout: (fn, ms) => setTimeout(fn, ms),
  clearTimeout: (h) => clearTimeout(h as ReturnType<typeof setTimeout>),
}

/**
 * Setup status for the onboarding gate and the Getting started card.
 *
 * loading -> ready | failed (error or no answer within the load timeout)
 * failed -> retry() -> loading
 * ready -> poll(true) refetches every pollMs without leaving ready; a failed poll keeps the last status
 * ready -> finish() | skipIntel() | dismiss() -> refetch status
 *
 * Only the latest fetch may set state; older results are dropped by a generation counter.
 */
export function createSetupState(api: SetupApi, opts: SetupOptions = {}) {
  const timers = opts.timers ?? defaultTimers
  const loadTimeoutMs = opts.loadTimeoutMs ?? LOAD_TIMEOUT_MS
  const pollMs = opts.pollMs ?? POLL_MS
  const [state, setState] = createSignal<SetupState>({ type: "loading" })
  const [actionError, setActionError] = createSignal<unknown>(undefined)
  let gen = 0
  let polling = false
  let pollTimer: unknown
  let disposed = false

  const clearPoll = () => {
    if (pollTimer !== undefined) timers.clearTimeout(pollTimer)
    pollTimer = undefined
  }

  /** Initial load or retry: shows loading, fails after the timeout. */
  async function load() {
    const mine = ++gen
    setState({ type: "loading" })
    const timeout = timers.setTimeout(() => {
      if (mine === gen) {
        gen++
        setState({ type: "failed" })
      }
    }, loadTimeoutMs)
    try {
      const status = await api.status()
      if (mine !== gen) return
      setState({ type: "ready", status })
    } catch {
      if (mine !== gen) return
      setState({ type: "failed" })
    } finally {
      timers.clearTimeout(timeout)
    }
  }

  const retry = load

  /** Background refetch. Keeps the current state on error. */
  async function refetch() {
    const mine = ++gen
    try {
      const status = await api.status()
      if (mine === gen && !disposed) setState({ type: "ready", status })
    } catch {
      // Transient; the next poll or action retries.
    }
  }

  const schedulePoll = () => {
    if (!polling || disposed) return
    pollTimer = timers.setTimeout(async () => {
      pollTimer = undefined
      if (state().type === "ready") await refetch()
      schedulePoll()
    }, pollMs)
  }

  /** Polls while `active` (Onboarding or the card is shown). */
  function poll(active: boolean) {
    if (active === polling) return
    polling = active
    clearPoll()
    if (active) schedulePoll()
  }

  async function act(op: () => Promise<unknown>): Promise<ActionResult> {
    setActionError(undefined)
    try {
      await op()
    } catch (error) {
      setActionError(error)
      return { ok: false, error }
    }
    await refetch()
    return { ok: true }
  }

  const finish = () => act(() => api.finish())
  const skipIntel = () => act(() => api.skipIntel())
  const dismiss = () => act(() => api.dismiss())

  function dispose() {
    disposed = true
    polling = false
    clearPoll()
    gen++
  }

  return {
    state,
    actionError,
    load,
    retry,
    /** Background refetch that keeps the ready state. */
    refetch,
    poll,
    startPolling: () => poll(true),
    stopPolling: () => poll(false),
    finish,
    skipIntel,
    dismiss,
    dispose,
  }
}
