import { describe, expect, test } from "bun:test"
import fc from "fast-check"
import { assertThemeRegistrable, REQUIRED_PALETTE_ENTRIES, ThemeRegistrationError } from "./validate"
import type { DesktopTheme } from "./types"

const hex = fc.integer({ min: 0, max: 0xffffff }).map((n) => `#${n.toString(16).padStart(6, "0")}`)
const palette = fc.record(Object.fromEntries(REQUIRED_PALETTE_ENTRIES.map((key) => [key, hex])) as Record<string, fc.Arbitrary<string>>)
const modes = ["light", "dark"] as const
const allEntries = modes.flatMap((mode) => REQUIRED_PALETTE_ENTRIES.map((key) => `${mode}.${key}`))

describe("custom theme rejection", () => {
  // Feature: bellu-brand-ui-consistency, Property 5: Custom theme rejection names exactly the missing entries
  // **Validates: Requirements 2.6**
  test("rejects with exactly the removed entries", () => {
    fc.assert(
      fc.property(palette, palette, fc.subarray(allEntries, { minLength: 1 }), (light, dark, removed) => {
        const variants: Record<string, Record<string, string>> = { light: { ...light }, dark: { ...dark } }
        for (const entry of removed) {
          const [mode, key] = entry.split(".")
          delete variants[mode][key]
        }
        const theme = { id: "custom", name: "Custom", light: { palette: variants.light }, dark: { palette: variants.dark } } as unknown as DesktopTheme
        let error: unknown
        try {
          assertThemeRegistrable(theme)
        } catch (e) {
          error = e
        }
        expect(error).toBeInstanceOf(ThemeRegistrationError)
        expect([...(error as ThemeRegistrationError).missingEntries].sort()).toEqual([...removed].sort())
      }),
      { numRuns: 100 },
    )
  })
})
