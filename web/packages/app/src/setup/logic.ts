// Pure setup/onboarding decisions. No UI, no I/O.
// SetupStatus mirrors the Go SetupStatus JSON; it will be replaced by the generated client type.

export type StepKey = "provider" | "intel" | "project"

export type SetupSteps = { provider: boolean; intel: boolean; project: boolean }

export type SetupStatus = {
  steps: SetupSteps
  done: number
  providers: number
  projects: number
  intel: { state: "signed_out" | "connected" | "revoked"; email?: string; skipped: boolean }
  own_graph: boolean
  finished: boolean
  dismissed: boolean
  source: { kind: "basic" | "hosted" | "self_hosted"; label: string }
  online_lookups: boolean
}

export type Gate = "failed" | "onboarding" | "home"

export type Progress = { done: number; label: string; checks: SetupSteps }

const ORDER: StepKey[] = ["provider", "intel", "project"]

/** null means the setup status failed to load or timed out. */
export function gate(state: SetupStatus | null): Gate {
  if (state === null) return "failed"
  if (state.providers <= 0) return "onboarding"
  if (!(state.finished || state.dismissed)) return "onboarding"
  return "home"
}

export function progress(steps: SetupSteps): Progress {
  const done = ORDER.filter((k) => steps[k]).length
  return { done, label: `${done} of 3`, checks: { provider: steps.provider, intel: steps.intel, project: steps.project } }
}

/** First unfinished step in order provider, intel, project; null when all are done. */
export function nextStep(steps: SetupSteps): StepKey | null {
  return ORDER.find((k) => !steps[k]) ?? null
}

/** Finish needs a connected provider only; Intel and project are optional. */
export function finishEnabled(state: Pick<SetupStatus, "providers">): boolean {
  return state.providers > 0
}

/** A scan starts after Finish exactly when a project is chosen and "Scan it now" is checked. */
export function scanOnFinish(project: string | null | undefined, scanNow: boolean): boolean {
  return !!project && scanNow
}

/** The Getting started card shows when status is loaded and not all steps are done. */
export function cardVisible(state: SetupStatus | null): boolean {
  if (state === null) return false
  return progress(state.steps).done < 3
}
