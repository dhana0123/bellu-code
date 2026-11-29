import { describe, expect, test } from "bun:test"
import fc from "fast-check"
import { readdirSync } from "node:fs"
import type { DesktopTheme } from "../types"
import { resolveBrandTokens, resolveThemeV2 } from "./resolve"

const dir = new URL("../themes/", import.meta.url)
const files = readdirSync(dir).filter((f) => f.endsWith(".json"))
const themes: DesktopTheme[] = await Promise.all(files.map((f) => Bun.file(new URL(f, dir)).json()))

function resolve(theme: DesktopTheme, scheme: "light" | "dark") {
  return resolveBrandTokens(resolveThemeV2(theme)[scheme], scheme)
}

describe("brand token theme switch round-trip", () => {
  test("bundled themes are loaded", () => {
    expect(themes.length).toBe(36)
  })

  // Feature: bellu-brand-ui-consistency, Property 2: Theme switch round-trip stability
  // **Validates: Requirements 20.6**
  test("resolving A, then B, then A yields identical Brand_Token values", () => {
    const idx = fc.integer({ min: 0, max: themes.length - 1 })
    fc.assert(
      fc.property(idx, idx, fc.constantFrom("light" as const, "dark" as const), (a, b, scheme) => {
        const first = resolve(themes[a], scheme)
        resolve(themes[b], scheme)
        const second = resolve(themes[a], scheme)
        expect(second).toEqual(first)
      }),
      { numRuns: 200 },
    )
  })
})
