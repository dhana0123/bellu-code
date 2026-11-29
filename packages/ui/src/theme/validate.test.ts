import { describe, expect, test } from "bun:test"
import { assertThemeRegistrable, missingThemeEntries, ThemeRegistrationError } from "./validate"
import type { DesktopTheme } from "./types"

const palette = {
  neutral: "#111111",
  ink: "#222222",
  primary: "#333333",
  accent: "#444444",
  success: "#555555",
  warning: "#666666",
  error: "#777777",
  info: "#888888",
  interactive: "#999999",
} as const
const theme = (light: object = palette, dark: object = palette) =>
  ({ id: "t", name: "T", light: { palette: light }, dark: { palette: dark } }) as unknown as DesktopTheme

describe("theme registration validation", () => {
  test("accepts a complete palette", () => {
    expect(missingThemeEntries(theme())).toEqual([])
    expect(() => assertThemeRegistrable(theme())).not.toThrow()
  })
  test("reports every missing entry", () => {
    const { ink: _i, accent: _a, ...rest } = palette
    const error = (() => {
      try {
        assertThemeRegistrable(theme(rest, { ...palette, interactive: "" }))
      } catch (e) {
        return e
      }
    })()
    expect(error).toBeInstanceOf(ThemeRegistrationError)
    expect((error as ThemeRegistrationError).missingEntries).toEqual([
      "light.ink",
      "light.accent",
      "dark.interactive",
    ])
  })
})
