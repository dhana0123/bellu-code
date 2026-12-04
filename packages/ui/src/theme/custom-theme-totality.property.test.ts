import { describe, expect, test } from "bun:test"
import fc from "fast-check"
import { assertThemeRegistrable, missingThemeEntries } from "./validate"
import { BRAND_TOKEN_SPECS, resolveBrandTokens, resolveThemeV2 } from "./v2/resolve"
import type { DesktopTheme, HexColor } from "./types"

const hex = fc
  .integer({ min: 0, max: 0xffffff })
  .map((n) => `#${n.toString(16).padStart(6, "0")}` as HexColor)

const palette = fc.record({
  neutral: hex,
  ink: hex,
  primary: hex,
  accent: hex,
  success: hex,
  warning: hex,
  error: hex,
  info: hex,
  interactive: hex,
})

const customTheme = fc.record({ light: palette, dark: palette }).map(
  ({ light, dark }) => ({ id: "custom", name: "Custom", light: { palette: light }, dark: { palette: dark } }) as DesktopTheme,
)

describe("custom theme registration totality", () => {
  // Feature: bellu-brand-ui-consistency, Property 4: Custom theme registration totality
  // **Validates: Requirements 2.5**
  test("complete palettes register and resolve every --v2-* and Brand_Token non-empty", () => {
    fc.assert(
      fc.property(customTheme, (theme) => {
        expect(missingThemeEntries(theme)).toEqual([])
        expect(() => assertThemeRegistrable(theme)).not.toThrow()

        const resolved = resolveThemeV2(theme)
        for (const scheme of ["light", "dark"] as const) {
          const v2 = resolved[scheme]
          const keys = Object.keys(v2)
          expect(keys.length).toBeGreaterThan(0)
          for (const key of keys) expect(String(v2[key]).trim()).not.toBe("")

          const brand = resolveBrandTokens(v2, scheme)
          for (const spec of BRAND_TOKEN_SPECS) {
            const value = brand.tokens[`--${spec.name}`]
            expect(typeof value).toBe("string")
            expect(value!.trim()).not.toBe("")
          }
        }
      }),
      { numRuns: 100 },
    )
  })
})
