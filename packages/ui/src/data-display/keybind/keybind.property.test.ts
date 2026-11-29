import { describe, expect, test } from "bun:test"
import fc from "fast-check"
import { keybindChips } from "./keybind"

describe("keybind chip rendering", () => {
  // Feature: bellu-brand-ui-consistency, Property 9: Keybind chip rendering matches key list
  // **Validates: Requirements 11.2, 11.7**
  test("one chip per key, same order, none for empty list, input not mutated", () => {
    fc.assert(
      fc.property(fc.array(fc.string(), { minLength: 0 }), (keys) => {
        const snapshot = [...keys]
        const chips = keybindChips(keys)
        expect(chips.length).toBe(keys.length)
        expect(chips).toEqual(snapshot)
        expect(keys).toEqual(snapshot)
        if (keys.length === 0) expect(chips).toEqual([])
        if (keys.length > 0) expect(chips).not.toBe(keys)
      }),
      { numRuns: 100 },
    )
  })

  test("undefined yields no chips", () => {
    expect(keybindChips(undefined)).toEqual([])
  })
})
