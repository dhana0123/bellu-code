import { describe, expect, test } from "bun:test"
import fc from "fast-check"
import { statePrecedence, STATE_PRECEDENCE, type InteractionState } from "./state-precedence"

describe("statePrecedence properties", () => {
  // Feature: bellu-brand-ui-consistency, Property 8: Interaction state precedence
  // **Validates: Requirements 17.4, 17.5, 17.7, 17.10**
  test("resolves highest-precedence state; focus is additive", () => {
    fc.assert(
      fc.property(
        fc.record({
          disabled: fc.boolean(),
          pressed: fc.boolean(),
          active: fc.boolean(),
          hover: fc.boolean(),
          focus: fc.boolean(),
        }),
        (flags) => {
          const order: InteractionState[] = ["disabled", "pressed", "active", "hover"]
          const expected: InteractionState = order.find((s) => flags[s as keyof typeof flags]) ?? "default"
          const result = statePrecedence(flags)
          expect(result.state).toBe(expected)
          expect(result.focus).toBe(flags.focus)
          expect(STATE_PRECEDENCE).toContain(result.state)
        },
      ),
      { numRuns: 100 },
    )
  })
})
