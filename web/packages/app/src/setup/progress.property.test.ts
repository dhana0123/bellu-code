import { describe, expect, test } from "vitest"
import fc from "fast-check"
import { cardVisible, nextStep, progress, type SetupStatus, type SetupSteps } from "./logic"

// Feature: onboarding-and-vuln-sources, Property 15: Progress count and next step
// **Validates: Requirements 3.2, 4.6, 5.7, 7.1, 7.2, 7.5, 7.6**
const steps = fc.record({ provider: fc.boolean(), intel: fc.boolean(), project: fc.boolean() })

function status(s: SetupSteps): SetupStatus {
  return {
    steps: s,
    done: 0,
    providers: 1,
    projects: 0,
    intel: { state: "signed_out", skipped: false },
    own_graph: false,
    finished: false,
    dismissed: false,
    source: { kind: "basic", label: "Basic" },
    online_lookups: false,
  }
}

describe("Property 15: Progress count and next step", () => {
  test("progress count, checks and label match the flags", () => {
    fc.assert(
      fc.property(steps, (s) => {
        const p = progress(s)
        const n = [s.provider, s.intel, s.project].filter(Boolean).length
        expect(p.done).toBe(n)
        expect(p.checks).toEqual(s)
        expect(p.label).toBe(`${n} of 3`)
      }),
      { numRuns: 100 },
    )
  })

  test("next step is the first false flag in order, null when all done", () => {
    fc.assert(
      fc.property(steps, (s) => {
        const expected = !s.provider ? "provider" : !s.intel ? "intel" : !s.project ? "project" : null
        expect(nextStep(s)).toBe(expected)
      }),
      { numRuns: 100 },
    )
  })

  test("card is visible exactly when status is loaded and done < 3", () => {
    fc.assert(
      fc.property(steps, (s) => {
        expect(cardVisible(status(s))).toBe(!(s.provider && s.intel && s.project))
      }),
      { numRuns: 100 },
    )
    expect(cardVisible(null)).toBe(false)
  })
})
