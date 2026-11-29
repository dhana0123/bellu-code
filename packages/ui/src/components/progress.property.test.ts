import { expect, test } from "bun:test"
import fc from "fast-check"
import { progressWidth } from "./progress"

const toNumber = (width: string) => Number(width.slice(0, -1))

// Feature: bellu-brand-ui-consistency, Property 10: Progress bar width matches percentage
// **Validates: Requirements 15.8**
test("Property 10: a percentage in [0, 100] maps to exactly p%", () => {
  fc.assert(
    fc.property(fc.double({ min: 0, max: 100, noNaN: true }), (p) => {
      expect(progressWidth(p)).toBe(`${p}%`)
    }),
    { numRuns: 100 },
  )
  fc.assert(
    fc.property(fc.integer({ min: 0, max: 100 }), (p) => {
      expect(progressWidth(p)).toBe(`${p}%`)
    }),
    { numRuns: 100 },
  )
})

// Feature: bellu-brand-ui-consistency, Property 10: Progress bar width matches percentage
// **Validates: Requirements 15.8**
test("Property 10: width is monotonic (p1 < p2 => width(p1) <= width(p2))", () => {
  fc.assert(
    fc.property(fc.double({ noNaN: true }), fc.double({ noNaN: true }), (a, b) => {
      const [p1, p2] = a < b ? [a, b] : [b, a]
      fc.pre(p1 < p2)
      expect(toNumber(progressWidth(p1))).toBeLessThanOrEqual(toNumber(progressWidth(p2)))
    }),
    { numRuns: 100 },
  )
})

// Feature: bellu-brand-ui-consistency, Property 10: Progress bar width matches percentage
// **Validates: Requirements 15.8**
test("Property 10: values outside [0, 100] are clamped, NaN counts as 0", () => {
  fc.assert(
    fc.property(fc.double({ min: 100, noNaN: true }), (p) => {
      expect(progressWidth(p)).toBe("100%")
    }),
    { numRuns: 100 },
  )
  fc.assert(
    fc.property(fc.double({ max: 0, noNaN: true }), (p) => {
      expect(toNumber(progressWidth(p))).toBe(0)
    }),
    { numRuns: 100 },
  )
  expect(progressWidth(Number.NaN)).toBe("0%")
})
