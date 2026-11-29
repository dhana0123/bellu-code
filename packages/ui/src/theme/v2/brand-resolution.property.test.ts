import { describe, test } from "bun:test"
import * as fc from "fast-check"
import { readdirSync } from "node:fs"
import type { DesktopTheme } from "../types"
import { BRAND_TOKEN_SPECS, resolveBrandTokens, resolveThemeV2 } from "./resolve"

const dir = new URL("../themes/", import.meta.url)
const names = readdirSync(dir)
  .filter((f) => f.endsWith(".json"))
  .map((f) => f.slice(0, -5))
  .sort()

const themes = new Map<string, ReturnType<typeof resolveThemeV2>>()
for (const name of names) {
  const theme: DesktopTheme = await Bun.file(new URL(`${name}.json`, dir)).json()
  themes.set(name, resolveThemeV2(theme))
}

describe("Brand_Token resolution completeness", () => {
  test("bundled themes are discovered", () => {
    if (names.length < 36) throw new Error(`expected 36 bundled themes, found ${names.length}`)
  })

  // Feature: bellu-brand-ui-consistency, Property 1: For any Bundled_Theme and any colour scheme (light or dark), resolving the theme's Brand_Tokens via resolveBrandTokens produces a non-empty string value for every declared Brand_Token name.
  // **Validates: Requirements 1.5, 2.8**
  test("every declared Brand_Token resolves to a non-empty value for any bundled theme and scheme", () => {
    fc.assert(
      fc.property(fc.constantFrom(...names), fc.constantFrom<"light" | "dark">("light", "dark"), (name, scheme) => {
        const resolved = themes.get(name)![scheme]
        const { tokens } = resolveBrandTokens(resolved, scheme)
        for (const spec of BRAND_TOKEN_SPECS) {
          const value = tokens[`--${spec.name}`]
          if (typeof value !== "string" || value.trim() === "") return false
        }
        return true
      }),
      { numRuns: 200 },
    )
  })
})
