import { describe, test } from "bun:test"
import * as fc from "fast-check"
import { readdirSync } from "node:fs"
import { contrastRatio } from "../color"
import type { DesktopTheme, HexColor, ResolvedV2Theme } from "../types"
import { resolveBrandTokens, resolveThemeV2 } from "./resolve"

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

type Rgba = { r: number; g: number; b: number; a: number }

function parseHex(value: string): Rgba | undefined {
  const m = /^#([0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})$/i.exec(value.trim())
  if (!m) return undefined
  let h = m[1]!
  if (h.length <= 4) h = [...h].map((c) => c + c).join("")
  const n = (i: number) => parseInt(h.slice(i, i + 2), 16)
  return { r: n(0), g: n(2), b: n(4), a: h.length === 8 ? n(6) / 255 : 1 }
}

/** Resolve a `var(--x)` reference (or literal) to a colour by following chains in the v2 theme. */
function resolveValue(v2: ResolvedV2Theme, value: string): Rgba | undefined {
  let current = value.trim()
  for (let i = 0; i < 12; i++) {
    const ref = /^var\(--([\w-]+)\)$/.exec(current)
    if (!ref) return parseHex(current)
    const key = ref[1]!
    const next = v2[key]
    if (next === undefined) {
      const m = /^v2-alpha-(dark|light)-(\d+)$/.exec(key)
      if (!m) return undefined
      const c = m[1] === "dark" ? 0 : 255
      return { r: c, g: c, b: c, a: Number(m[2]) / 100 }
    }
    current = next.trim()
  }
  return undefined
}

function toHex(r: number, g: number, b: number): HexColor {
  const h = (n: number) => Math.round(n).toString(16).padStart(2, "0")
  return `#${h(r)}${h(g)}${h(b)}` as HexColor
}

function composite(fg: Rgba, bg: Rgba): HexColor {
  const mix = (a: number, b: number) => a * fg.a + b * (1 - fg.a)
  return toHex(mix(fg.r, bg.r), mix(fg.g, bg.g), mix(fg.b, bg.b))
}

const WHITE: Rgba = { r: 255, g: 255, b: 255, a: 1 }

/** Contrast of `fgValue` on `bgValue`; a translucent `bgValue` is composited over `backdrop` (default white). */
function ratioOf(v2: ResolvedV2Theme, fgValue: string, bgValue: string, backdrop?: string): number {
  const bgRaw = resolveValue(v2, bgValue)
  const fgRaw = resolveValue(v2, fgValue)
  if (!bgRaw || !fgRaw) throw new Error(`cannot resolve ${fgValue} / ${bgValue}`)
  const under = backdrop ? parseHex(composite(resolveValue(v2, backdrop)!, WHITE))! : WHITE
  const bgHex = composite(bgRaw, under)
  const bg = parseHex(bgHex)!
  return contrastRatio(composite(fgRaw, bg), bgHex)
}

const BASE_BG = "var(--v2-background-bg-base)"

describe("Brand contrast compliance", () => {
  // Feature: bellu-brand-ui-consistency, Property 6: For any Bundled_Theme, colour scheme and text/icon/boundary Brand_Token pair, the resolved pair meets 4.5:1 (text) or 3:1 (icon/boundary), using the base-text fallback when the preferred pair fails, without mutating theme values.
  // **Validates: Requirements 5.2, 6.9, 6.11, 7.3, 7.4, 7.6, 7.7, 10.5, 14.3, 16.15, 18.1, 18.2, 18.3, 18.4**
  test("resolved text, icon and boundary pairs meet their thresholds in every theme and scheme", () => {
    fc.assert(
      fc.property(fc.constantFrom(...names), fc.constantFrom<"light" | "dark">("light", "dark"), (name, scheme) => {
        const v2 = themes.get(name)![scheme]
        const before = JSON.stringify(v2)
        const { tokens } = resolveBrandTokens(v2, scheme)
        const failures: string[] = []
        const check = (fg: string, bg: string, min: number) => {
          // Token backgrounds (the active tint is a translucent overlay) sit on the base background.
          const ratio = bg.startsWith("brand-")
            ? ratioOf(v2, tokens[`--${fg}`]!, tokens[`--${bg}`]!, BASE_BG)
            : ratioOf(v2, tokens[`--${fg}`]!, BASE_BG)
          if (ratio < min) failures.push(`${fg} on ${bg}: ${ratio.toFixed(2)} < ${min}`)
        }
        check("brand-text", "bg-base", 4.5)
        check("brand-text-muted", "bg-base", 4.5)
        check("brand-active-text", "brand-active-bg", 4.5)
        check("brand-tooltip-text", "brand-tooltip-bg", 4.5)
        check("brand-icon", "bg-base", 3)
        check("brand-control-boundary", "bg-base", 3)
        if (JSON.stringify(v2) !== before) failures.push("theme values were mutated")
        if (failures.length > 0) throw new Error(`${name} (${scheme}): ${failures.join("; ")}`)
        return true
      }),
      { numRuns: 300 },
    )
  })
})
