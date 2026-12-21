import { describe, expect, test } from "vitest"
import { cardVisible, finishEnabled, gate, nextStep, progress, scanOnFinish, type SetupStatus } from "./logic"

const base: SetupStatus = {
  steps: { provider: true, intel: false, project: false },
  done: 1,
  providers: 1,
  projects: 0,
  intel: { state: "signed_out", skipped: false },
  own_graph: false,
  finished: false,
  dismissed: false,
  source: { kind: "basic", label: "Basic · OSV" },
  online_lookups: true,
}

describe("setup logic", () => {
  test("gate", () => {
    expect(gate(null)).toBe("failed")
    expect(gate({ ...base, providers: 0, finished: true })).toBe("onboarding")
    expect(gate(base)).toBe("onboarding")
    expect(gate({ ...base, dismissed: true })).toBe("home")
  })
  test("progress and nextStep", () => {
    expect(progress(base.steps).label).toBe("1 of 3")
    expect(nextStep(base.steps)).toBe("intel")
    expect(nextStep({ provider: true, intel: true, project: true })).toBeNull()
  })
  test("finish, scan, card", () => {
    expect(finishEnabled({ providers: 0 })).toBe(false)
    expect(finishEnabled(base)).toBe(true)
    expect(scanOnFinish("/p", true)).toBe(true)
    expect(scanOnFinish(null, true)).toBe(false)
    expect(scanOnFinish("/p", false)).toBe(false)
    expect(cardVisible(null)).toBe(false)
    expect(cardVisible(base)).toBe(true)
    expect(cardVisible({ ...base, steps: { provider: true, intel: true, project: true } })).toBe(false)
  })
})
