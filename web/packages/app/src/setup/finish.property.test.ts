import { describe, expect, test } from "vitest"
import fc from "fast-check"
import { finishEnabled, scanOnFinish } from "./logic"

// Feature: onboarding-and-vuln-sources, Property 17: Finish and scan-on-finish rules
// **Validates: Requirements 4.2, 5.1, 6.3, 6.4**
describe("Property 17: Finish and scan-on-finish rules", () => {
  test("finishEnabled is true exactly when providers > 0, regardless of other fields", () => {
    fc.assert(
      fc.property(
        fc.integer({ min: -3, max: 10 }),
        fc.constantFrom("signed_out", "connected", "revoked"),
        fc.boolean(),
        fc.integer({ min: 0, max: 10 }),
        fc.boolean(),
        fc.boolean(),
        (providers, intelState, skipped, projects, finished, dismissed) => {
          const state = { providers, intel: { state: intelState, skipped }, projects, finished, dismissed }
          expect(finishEnabled(state)).toBe(providers > 0)
        },
      ),
      { numRuns: 100 },
    )
  })

  test("scanOnFinish is true exactly when a non-empty project is chosen and scanNow is true", () => {
    fc.assert(
      fc.property(fc.option(fc.string(), { nil: undefined }), fc.constantFrom(null, undefined, "x"), fc.boolean(), (p, n, scanNow) => {
        const project = p === undefined ? (n as string | null | undefined) : p
        expect(scanOnFinish(project, scanNow)).toBe(!!project && project.length > 0 && scanNow)
      }),
      { numRuns: 100 },
    )
  })
})
