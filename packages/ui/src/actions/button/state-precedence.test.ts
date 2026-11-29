import { describe, expect, test } from "bun:test"
import { statePrecedence } from "./state-precedence"

describe("statePrecedence", () => {
  test("defaults", () => expect(statePrecedence({})).toEqual({ state: "default", focus: false }))
  test("disabled beats everything", () =>
    expect(statePrecedence({ disabled: true, pressed: true, active: true, hover: true, focus: true })).toEqual({
      state: "disabled",
      focus: true,
    }))
  test("pressed > active > hover", () => {
    expect(statePrecedence({ pressed: true, active: true, hover: true }).state).toBe("pressed")
    expect(statePrecedence({ active: true, hover: true }).state).toBe("active")
    expect(statePrecedence({ hover: true }).state).toBe("hover")
  })
  test("focus alone is additive", () => expect(statePrecedence({ focus: true })).toEqual({ state: "default", focus: true }))
})
