import { describe, expect, test } from "vitest"
import fc from "fast-check"
import { gate, type SetupStatus } from "./logic"

// Feature: onboarding-and-vuln-sources, Property 16: Gate decision
// **Validates: Requirements 1.2, 2.1, 2.2, 2.3**

const status = (providers: number, finished: boolean, dismissed: boolean): SetupStatus => ({
  steps: { provider: providers > 0, intel: false, project: false },
  done: 0,
  providers,
  projects: 0,
  intel: { state: "signed_out", skipped: false },
  own_graph: false,
  finished,
  dismissed,
  source: { kind: "basic", label: "Basic" },
  online_lookups: false,
})

describe("Property 16: Gate decision", () => {
  test("null load failure is failed", () => {
    expect(gate(null)).toBe("failed")
  })

  test("no providers is onboarding regardless of finished/dismissed", () => {
    fc.assert(
      fc.property(fc.integer({ min: -3, max: 0 }), fc.boolean(), fc.boolean(), (p, f, d) => {
        expect(gate(status(p, f, d))).toBe("onboarding")
      }),
      { numRuns: 100 },
    )
  })

  test("providers with neither finished nor dismissed is onboarding", () => {
    fc.assert(
      fc.property(fc.integer({ min: 1, max: 50 }), (p) => {
        expect(gate(status(p, false, false))).toBe("onboarding")
      }),
      { numRuns: 100 },
    )
  })

  test("providers with finished or dismissed is home", () => {
    fc.assert(
      fc.property(
        fc.integer({ min: 1, max: 50 }),
        fc.constantFrom<[boolean, boolean]>([true, false], [false, true], [true, true]),
        (p, [f, d]) => {
          expect(gate(status(p, f, d))).toBe("home")
        },
      ),
      { numRuns: 100 },
    )
  })
})
