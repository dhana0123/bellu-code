import fc from "fast-check"
import { describe, it, expect } from "vitest"
import { formatAge } from "./cache-age"

function model(age: number): string {
  const s = Math.floor(age)
  if (s < 60) return "Updated just now"
  if (s < 3600) return `Updated ${Math.floor(s / 60)}m ago`
  if (s < 86400) return `Updated ${Math.floor(s / 3600)}h ago`
  return `Updated ${Math.floor(s / 86400)}d ago`
}

describe("cache age properties", () => {
  it("Property 25: Cache age text", () => {
    // Feature: onboarding-and-vuln-sources, Property 25: Cache age text
    // **Validates: Requirements 11.4**
    const age = fc.oneof(
      fc.double({ min: 0, max: 100 * 86400, noNaN: true }),
      fc.integer({ min: 0, max: 100 * 86400 }),
      fc.constantFrom(0, 59, 59.9, 60, 3599, 3599.9, 3600, 86399, 86399.9, 86400),
    )
    fc.assert(fc.property(age, (a) => {
      expect(formatAge(a)).toBe(model(a))
    }), { numRuns: 200 })
  })
})
