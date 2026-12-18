import { describe, expect, test } from "vitest"
import fc from "fast-check"
import { clampLines, shouldFollow } from "./view-helpers"

describe("shouldFollow", () => {
  test("boundary at 80px", () => {
    expect(shouldFollow({ scrollTop: 520, clientHeight: 400, scrollHeight: 1000 })).toBe(true)
    expect(shouldFollow({ scrollTop: 519, clientHeight: 400, scrollHeight: 1000 })).toBe(false)
    expect(shouldFollow({ scrollTop: 600, clientHeight: 400, scrollHeight: 1000 })).toBe(true)
  })
  test("property: equals distance <= 80", () => {
    fc.assert(
      fc.property(fc.nat(10000), fc.nat(2000), fc.nat(12000), (scrollTop, clientHeight, scrollHeight) => {
        expect(shouldFollow({ scrollTop, clientHeight, scrollHeight })).toBe(scrollHeight - scrollTop - clientHeight <= 80)
      }),
    )
  })
})

describe("clampLines", () => {
  test("examples", () => {
    expect(clampLines("")).toBe(1)
    expect(clampLines("a")).toBe(1)
    expect(clampLines("a\nb\nc")).toBe(3)
    expect(clampLines("1\n2\n3\n4\n5\n6\n7\n8\n9\n10")).toBe(8)
  })
  test("property: always within 1..8", () => {
    fc.assert(fc.property(fc.string(), (s) => {
      const n = clampLines(s)
      expect(n).toBeGreaterThanOrEqual(1)
      expect(n).toBeLessThanOrEqual(8)
    }))
  })
})
