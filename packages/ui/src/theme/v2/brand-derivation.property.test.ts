import { describe, expect, test } from "bun:test"
import fc from "fast-check"
import { readdirSync } from "node:fs"
import type { DesktopTheme } from "../types"
import { BRAND_TOKEN_SPECS, resolveBrandTokens, resolveThemeV2 } from "./resolve"

const dir = new URL("../themes/", import.meta.url)
const names = readdirSync(dir)
  .filter((f) => f.endsWith(".json") && f !== "oc-2.json")
  .map((f) => f.slice(0, -5))
const themes = new Map<string, DesktopTheme>()
for (const name of names) themes.set(name, await Bun.file(new URL(`${name}.json`, dir)).json())

const PASTELS: Record<string, string> = {
  "brand-pastel-lilac": "purple",
  "brand-pastel-mint": "green",
  "brand-pastel-sky": "blue",
  "brand-pastel-peach": "orange",
  "brand-pastel-pink": "pink",
}

// Anything that is a colour literal: hex, or an rgb/hsl/oklch/etc. function.
const LITERAL = /#[0-9a-f]{3,8}\b|\b(?:rgba?|hsla?|hwb|lab|lch|oklab|oklch)\(/i
const COLOR_KINDS = new Set(["color", "state", "border", "text", "icon", "boundary"])

describe("brand colour derivation", () => {
  test("covers all non-oc2 bundled themes", () => {
    expect(names.length).toBe(35)
  })

  test("every colour Brand_Token is derived only from var()/color-mix() of the theme's --v2 tokens", () => {
    // Feature: bellu-brand-ui-consistency, Property 3: Non-oc2 colour derivation has no hardcoded palette literals
    // Validates: Requirements 2.2, 2.7
    fc.assert(
      fc.property(fc.constantFrom(...names), fc.constantFrom("light", "dark" as const), (name, scheme) => {
        const v2 = resolveThemeV2(themes.get(name)!)[scheme as "light" | "dark"]
        const { tokens, unresolved } = resolveBrandTokens(v2, scheme as "light" | "dark")
        expect(unresolved).toEqual([])
        for (const spec of BRAND_TOKEN_SPECS) {
          if (spec.sourceV2Keys.length === 0 || !COLOR_KINDS.has(spec.kind)) continue
          const value = tokens[`--${spec.name}`]!
          expect(value).toBeTruthy()
          expect(value).not.toMatch(LITERAL)
          // Every var() reference must point at a --v2 token or a brand token that is itself derived.
          const refs = [...value.matchAll(/var\(--([\w-]+)\)/g)].map((m) => m[1]!)
          expect(refs.length).toBeGreaterThan(0)
          for (const r of refs) expect(r.startsWith("v2-")).toBe(true)
          // Nothing left once var() refs and the allowed syntax are removed.
          const rest = value
            .replace(/var\(--[\w-]+\)/g, "")
            .replace(/color-mix\(in srgb,|\d+%|[,()]/g, "")
            .replace(/2px solid/, "")
            .trim()
          expect(rest).toBe("")
        }
      }),
      { numRuns: 200 },
    )
  })

  test("each pastel is 22% matching accent hue over 78% base background", () => {
    // Feature: bellu-brand-ui-consistency, Property 3: Non-oc2 colour derivation has no hardcoded palette literals
    // Validates: Requirements 2.2, 2.7
    fc.assert(
      fc.property(fc.constantFrom(...names), fc.constantFrom("light", "dark" as const), (name, scheme) => {
        const v2 = resolveThemeV2(themes.get(name)!)[scheme as "light" | "dark"]
        const { tokens } = resolveBrandTokens(v2, scheme as "light" | "dark")
        for (const [token, hue] of Object.entries(PASTELS)) {
          const m = /^color-mix\(in srgb, var\(--([\w-]+)\) ([\d.]+)%, var\(--([\w-]+)\) ([\d.]+)%\)$/.exec(
            tokens[`--${token}`]!,
          )
          expect(m).not.toBeNull()
          expect(m![1]).toBe(`v2-${hue}-600`)
          expect(Math.abs(Number(m![2]) - 22)).toBeLessThan(1e-9)
          expect(m![3]).toBe("v2-background-bg-base")
          expect(Math.abs(Number(m![4]) - 78)).toBeLessThan(1e-9)
          expect(v2[m![1]!]).toBeDefined()
          expect(v2[m![3]!]).toBeDefined()
        }
      }),
      { numRuns: 200 },
    )
  })
})
