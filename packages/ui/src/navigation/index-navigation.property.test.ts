import { describe, expect, test } from "bun:test"
import fc from "fast-check"
import { stepIndex, stepValue } from "./index-navigation"

// Feature: bellu-brand-ui-consistency, Property 11: List/slider index navigation wraps correctly
// **Validates: Requirements 9.6, 8.8, 8.14**
describe("Property 11: list/slider index navigation", () => {
  test("list index wraps next and previous", () => {
    fc.assert(
      fc.property(fc.integer({ min: 1, max: 50 }), fc.nat(), (n, raw) => {
        const i = raw % n
        expect(stepIndex(i, n, "next")).toBe((i + 1) % n)
        expect(stepIndex(i, n, "previous")).toBe((i - 1 + n) % n)
      }),
      { numRuns: 100 },
    )
  })

  test("empty list yields -1", () => {
    fc.assert(
      fc.property(fc.integer(), fc.integer({ max: 0 }), (i, n) => {
        expect(stepIndex(i, n, "next")).toBe(-1)
        expect(stepIndex(i, n, "previous")).toBe(-1)
      }),
      { numRuns: 100 },
    )
  })

  test("slider moves exactly one step, clamped to min and max", () => {
    fc.assert(
      fc.property(
        fc.integer({ min: -1000, max: 1000 }),
        fc.integer({ min: 0, max: 1000 }),
        fc.integer({ min: 1, max: 100 }),
        fc.nat(),
        (min, span, step, raw) => {
          const max = min + span
          const value = min + (raw % (span + 1))
          const up = stepValue(value, step, min, max, "next")
          const down = stepValue(value, step, min, max, "previous")
          expect(up).toBe(Math.min(max, value + step))
          expect(down).toBe(Math.max(min, value - step))
          expect(up).toBeGreaterThanOrEqual(min)
          expect(up).toBeLessThanOrEqual(max)
          expect(down).toBeGreaterThanOrEqual(min)
          expect(down).toBeLessThanOrEqual(max)
        },
      ),
      { numRuns: 100 },
    )
  })
})
