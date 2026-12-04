// @refresh reload

import { contrastRatio, generateNeutralScale, hexToOklch, oklchToHex, shift } from "../color"
import { mapV2Foreground } from "./foreground"
import { mapV2Semantics, mergeV2Tokens } from "./mapping"
import type { DesktopTheme, HexColor, ResolvedV2Theme, ThemeVariant, V2ColorValue } from "../types"
import { V2_PRIMITIVES_DEFAULT } from "./default-primitives"

const V2_STEPS = [100, 200, 300, 400, 500, 600, 700, 800, 900, 1000, 1100, 1200] as const

interface PaletteInput {
  neutral: HexColor
  ink: HexColor
  primary: HexColor
  accent: HexColor
  success: HexColor
  warning: HexColor
  error: HexColor
  info: HexColor
  interactive: HexColor
  diffAdd: HexColor
  diffDelete: HexColor
}

function clamp(v: number, min: number, max: number) {
  return Math.max(min, Math.min(max, v))
}

/** v2 ramps: 100 = lightest, 1200 = darkest — wider spread than v1 `generateScale`. */
function generateV2HueScale(seed: HexColor, isDark: boolean): HexColor[] {
  const base = hexToOklch(seed)
  const chromaBoost = isDark ? 1 : 1.05

  const lightSteps = [
    0.99,
    0.965,
    0.93,
    0.885,
    0.835,
    clamp(base.l, 0.48, 0.72),
    clamp(base.l - 0.07, 0.4, 0.64),
    clamp(base.l - 0.14, 0.32, 0.55),
    clamp(base.l - 0.21, 0.24, 0.46),
    clamp(base.l - 0.28, 0.17, 0.38),
    clamp(base.l - 0.34, 0.12, 0.3),
    clamp(base.l - 0.4, 0.08, 0.22),
  ]

  const chromaMultipliers = [0.28, 0.48, 0.68, 0.86, 1.02, 1.28, 1.34, 1.28, 1.18, 1.08, 0.98, 0.88]

  return lightSteps.map((l, i) =>
    oklchToHex({
      l,
      c: base.c * chromaMultipliers[i]! * chromaBoost,
      h: base.h,
    }),
  )
}

/** Grey ramp: 100 = lightest, 1200 = darkest. Derived from palette neutral → ink like v1. */
function generateV2NeutralScale(neutral: HexColor, ink: HexColor, isDark: boolean): HexColor[] {
  const scale = generateNeutralScale(neutral, isDark, ink)

  return isDark ? scale.toReversed() : scale
}

function assignHueRamp(prefix: string, scale: HexColor[]): Record<string, V2ColorValue> {
  const tokens: Record<string, V2ColorValue> = {}

  for (let i = 0; i < V2_STEPS.length; i++) {
    tokens[`v2-${prefix}-${V2_STEPS[i]}`] = scale[i]!
  }

  return tokens
}

function readPalette(variant: ThemeVariant): PaletteInput {
  if ("palette" in variant && variant.palette) {
    const palette = variant.palette

    return {
      neutral: palette.neutral,
      ink: palette.ink,
      primary: palette.primary,
      accent: palette.accent ?? palette.info,
      success: palette.success,
      warning: palette.warning,
      error: palette.error,
      info: palette.info,
      interactive: palette.interactive ?? palette.primary,
      diffAdd: palette.diffAdd ?? shift(palette.success, { c: 0.55, l: 0.14 }),
      diffDelete: palette.diffDelete ?? palette.error,
    }
  }

  if ("seeds" in variant && variant.seeds) {
    const seeds = variant.seeds

    return {
      neutral: seeds.neutral,
      ink: seeds.neutral,
      primary: seeds.primary,
      accent: seeds.info,
      success: seeds.success,
      warning: seeds.warning,
      error: seeds.error,
      info: seeds.info,
      interactive: seeds.interactive,
      diffAdd: seeds.diffAdd,
      diffDelete: seeds.diffDelete,
    }
  }

  throw new Error("Theme variant requires `palette` or `seeds`")
}

/** Build v2 primitive ramps (100 = lightest). Alpha ramps are static in `v2/styles/colors.css`. */
export function generateV2Primitives(variant: ThemeVariant, isDark: boolean): Record<string, V2ColorValue> {
  const colors = readPalette(variant)
  const grey = generateV2NeutralScale(colors.neutral, colors.ink, isDark)
  const blue = generateV2HueScale(colors.interactive, isDark)
  const green = generateV2HueScale(colors.success, isDark)
  const yellow = generateV2HueScale(colors.warning, isDark)
  const red = generateV2HueScale(colors.error, isDark)
  const purple = generateV2HueScale(colors.accent, isDark)
  const pink = generateV2HueScale(colors.info, isDark)
  const orange = generateV2HueScale(shift(colors.warning, { h: -22, l: -0.082, c: 0.94 }), isDark)
  const cyan = generateV2HueScale(shift(colors.info, { h: -12, l: 0.128, c: 1.12 }), isDark)

  return {
    ...V2_PRIMITIVES_DEFAULT,
    ...assignHueRamp("grey", grey),
    ...assignHueRamp("blue", blue),
    ...assignHueRamp("green", green),
    ...assignHueRamp("yellow", yellow),
    ...assignHueRamp("red", red),
    ...assignHueRamp("purple", purple),
    ...assignHueRamp("pink", pink),
    ...assignHueRamp("orange", orange),
    ...assignHueRamp("cyan", cyan),
  }
}

export function resolveThemeVariantV2(variant: ThemeVariant, isDark: boolean): ResolvedV2Theme {
  const primitives = generateV2Primitives(variant, isDark)
  const semantics = mapV2Semantics(isDark)
  const foreground = mapV2Foreground(readPalette(variant).ink, isDark, primitives, variant.overrides)

  return mergeV2Tokens(primitives, semantics, foreground, variant.v2Overrides ?? {})
}

export function resolveThemeV2(theme: DesktopTheme): { light: ResolvedV2Theme; dark: ResolvedV2Theme } {
  return {
    light: resolveThemeVariantV2(theme.light, false),
    dark: resolveThemeVariantV2(theme.dark, true),
  }
}

export function themeV2ToCss(tokens: ResolvedV2Theme): string {
  return Object.entries(tokens)
    .map(([key, value]) => `--${key}: ${value};`)
    .join("\n  ")
}

export interface BrandTokenSpec {
  /** Token name without the leading dashes, e.g. `brand-hover-bg`. */
  name: string
  /** Source `--v2-*` keys (without dashes). Empty when the token is a constant. */
  sourceV2Keys: string[]
  kind: "radius" | "border" | "elevation" | "state" | "color" | "font" | "text" | "icon" | "boundary"
}

export interface ResolvedBrandTheme {
  /** `--brand-hover-bg` -> `var(--v2-...)` or an `oc-2` literal when the source key was missing. */
  tokens: Record<string, string>
  /** Token names that fell back to the `oc-2` value. */
  unresolved: string[]
}

type Scheme = "light" | "dark"

const SANS = '"Inter", ui-sans-serif, system-ui, -apple-system, "Segoe UI", sans-serif'
const MONO = '"IBM Plex Mono", ui-monospace, SFMono-Regular, Menlo, Consolas, monospace'

const TEXT_BASE = "v2-text-text-base"
const BG_BASE = "v2-background-bg-base"

const pastel = (hue: string): BrandTokenSpec["sourceV2Keys"] => [`v2-${hue}-600`, BG_BASE]

/** Every Brand_Token that is derived from `--v2-*` keys. Constants have no source keys. */
export const BRAND_TOKEN_SPECS: BrandTokenSpec[] = [
  { name: "brand-radius", sourceV2Keys: [], kind: "radius" },
  { name: "brand-border-width", sourceV2Keys: [], kind: "border" },
  { name: "brand-border-color", sourceV2Keys: ["v2-border-border-base"], kind: "border" },
  { name: "brand-border-color-strong", sourceV2Keys: ["v2-border-border-strong"], kind: "border" },
  { name: "brand-elevation", sourceV2Keys: [], kind: "elevation" },
  { name: "brand-hover-bg", sourceV2Keys: ["v2-overlay-simple-overlay-hover"], kind: "state" },
  { name: "brand-pressed-bg", sourceV2Keys: ["v2-overlay-simple-overlay-pressed"], kind: "state" },
  { name: "brand-active-bg", sourceV2Keys: ["v2-overlay-simple-overlay-pressed"], kind: "state" },
  { name: "brand-active-text", sourceV2Keys: [TEXT_BASE], kind: "text" },
  { name: "brand-tooltip-bg", sourceV2Keys: ["v2-background-bg-contrast"], kind: "state" },
  { name: "brand-tooltip-text", sourceV2Keys: ["v2-text-text-contrast", "v2-background-bg-contrast"], kind: "text" },
  { name: "brand-focus-ring", sourceV2Keys: ["v2-border-border-focus"], kind: "state" },
  { name: "brand-disabled-opacity", sourceV2Keys: [], kind: "state" },
  { name: "brand-disabled-bg", sourceV2Keys: [TEXT_BASE, BG_BASE], kind: "state" },
  { name: "brand-text", sourceV2Keys: [TEXT_BASE], kind: "text" },
  { name: "brand-text-muted", sourceV2Keys: ["v2-text-text-muted", BG_BASE], kind: "text" },
  { name: "brand-icon", sourceV2Keys: ["v2-icon-icon-muted", BG_BASE], kind: "icon" },
  { name: "brand-control-boundary", sourceV2Keys: ["v2-border-border-strong", BG_BASE], kind: "boundary" },
  { name: "brand-font-sans", sourceV2Keys: [], kind: "font" },
  { name: "brand-font-mono", sourceV2Keys: [], kind: "font" },
  { name: "brand-pastel-lilac", sourceV2Keys: pastel("purple"), kind: "color" },
  { name: "brand-pastel-mint", sourceV2Keys: pastel("green"), kind: "color" },
  { name: "brand-pastel-sky", sourceV2Keys: pastel("blue"), kind: "color" },
  { name: "brand-pastel-peach", sourceV2Keys: pastel("orange"), kind: "color" },
  { name: "brand-pastel-pink", sourceV2Keys: pastel("pink"), kind: "color" },
]

/** `oc-2` values per scheme, used when a source key is missing. Matches `styles/brand.css`. */
const OC2: Record<Scheme, Record<string, string>> = {
  light: {
    "brand-border-color": "rgba(10, 10, 10, 0.12)",
    "brand-border-color-strong": "rgba(10, 10, 10, 0.4)",
    "brand-hover-bg": "#eef1ec",
    "brand-pressed-bg": "#e1e6df",
    "brand-active-bg": "#e1e6df",
    "brand-active-text": "#0a0a0a",
    "brand-tooltip-bg": "#0a0a0a",
    "brand-tooltip-text": "#ffffff",
    "brand-focus-ring": "2px solid #ff4a23",
    "brand-disabled-bg": "#f0f0f0",
    "brand-text": "#0a0a0a",
    "brand-text-muted": "#5c5c5c",
    "brand-icon": "#5c5c5c",
    "brand-control-boundary": "#0a0a0a",
    "brand-pastel-lilac": "#e4dbf8",
    "brand-pastel-mint": "#d8f4de",
    "brand-pastel-sky": "#d3e4ff",
    "brand-pastel-peach": "#ffe4c6",
    "brand-pastel-pink": "#fbd3f2",
  },
  dark: {
    "brand-border-color": "rgba(244, 244, 242, 0.14)",
    "brand-border-color-strong": "rgba(244, 244, 242, 0.4)",
    "brand-hover-bg": "#1d1f1c",
    "brand-pressed-bg": "#272a26",
    "brand-active-bg": "#272a26",
    "brand-active-text": "#f4f4f2",
    "brand-tooltip-bg": "#f4f4f2",
    "brand-tooltip-text": "#0b0b0b",
    "brand-focus-ring": "2px solid #ff7f5e",
    "brand-disabled-bg": "#1a1a1a",
    "brand-text": "#f4f4f2",
    "brand-text-muted": "#aeaeae",
    "brand-icon": "#aeaeae",
    "brand-control-boundary": "#f4f4f2",
    "brand-pastel-lilac": "#3b3158",
    "brand-pastel-mint": "#1f3d29",
    "brand-pastel-sky": "#1e2c44",
    "brand-pastel-peach": "#3d2e1d",
    "brand-pastel-pink": "#4a2340",
  },
}

const TEXT_MIN = 4.5
const GRAPHIC_MIN = 3

interface Rgba {
  r: number
  g: number
  b: number
  a: number
}

function parseHex(value: string): Rgba | undefined {
  const m = /^#([0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})$/i.exec(value.trim())
  if (!m) return undefined
  let h = m[1]!
  if (h.length <= 4) h = [...h].map((c) => c + c).join("")
  const n = (i: number) => parseInt(h.slice(i, i + 2), 16)
  return { r: n(0), g: n(2), b: n(4), a: h.length === 8 ? n(6) / 255 : 1 }
}

/** Follow `var(--v2-x)` chains inside the resolved theme. Returns undefined when it cannot reach a colour. */
function resolveColor(v2: ResolvedV2Theme, key: string): Rgba | undefined {
  let current: string | undefined = key
  for (let depth = 0; depth < 10 && current !== undefined; depth++) {
    const value: string | undefined = v2[current]
    if (value === undefined) {
      // Alpha ramps live in CSS only: dark = black, light = white at N%.
      const m = /^v2-alpha-(dark|light)-(\d+)$/.exec(current)
      if (!m) return undefined
      const c = m[1] === "dark" ? 0 : 255
      return { r: c, g: c, b: c, a: Number(m[2]) / 100 }
    }
    const ref = /^var\(--([\w-]+)\)$/.exec(value.trim())
    if (!ref) return parseHex(value)
    current = ref[1]
  }
  return undefined
}

function toHex(c: { r: number; g: number; b: number }) {
  const h = (n: number) => Math.round(n).toString(16).padStart(2, "0")
  return `#${h(c.r)}${h(c.g)}${h(c.b)}` as HexColor
}

function over(fg: Rgba, bg: Rgba): HexColor {
  const mix = (a: number, b: number) => a * fg.a + b * (1 - fg.a)
  return toHex({ r: mix(fg.r, bg.r), g: mix(fg.g, bg.g), b: mix(fg.b, bg.b) })
}

/**
 * Contrast of `fg` on `bg` keys. Returns undefined when either colour cannot be read
 * (the preferred pair is then kept, since it cannot be shown to fail).
 */
function ratio(v2: ResolvedV2Theme, fgKey: string, bgKey: string): number | undefined {
  const bg = resolveColor(v2, bgKey)
  const fg = resolveColor(v2, fgKey)
  if (!bg || !fg) return undefined
  const base = over(bg, { r: 255, g: 255, b: 255, a: 1 })
  return contrastRatio(over(fg, { ...parseHex(base)!, a: 1 }), base)
}

const ref = (key: string) => `var(--${key})`

/**
 * Resolve every Brand_Token for a theme. Pure: no DOM access, theme values are never modified.
 * Missing source keys fall back to the `oc-2` value for `colorScheme` and are listed in `unresolved`.
 */
export function resolveBrandTokens(v2: ResolvedV2Theme, colorScheme: Scheme): ResolvedBrandTheme {
  const tokens: Record<string, string> = {}
  const unresolved: string[] = []
  const pins = OC2[colorScheme]
  const has = (key: string) => v2[key] !== undefined

  for (const spec of BRAND_TOKEN_SPECS) {
    const out = (value: string) => {
      tokens[`--${spec.name}`] = value
    }
    if (spec.sourceV2Keys.length === 0) {
      if (spec.name === "brand-radius") out("4px")
      else if (spec.name === "brand-border-width") out("1px")
      else if (spec.name === "brand-elevation") out("0 0 0 1px var(--brand-border-color)")
      else if (spec.name === "brand-disabled-opacity") out("0.5")
      else if (spec.name === "brand-font-sans") out(SANS)
      else if (spec.name === "brand-font-mono") out(MONO)
      continue
    }
    if (!spec.sourceV2Keys.every(has)) {
      out(pins[spec.name]!)
      unresolved.push(spec.name)
      continue
    }
    const [first] = spec.sourceV2Keys as [string, ...string[]]
    const base = (name: string) => (has(TEXT_BASE) ? ref(TEXT_BASE) : pins[name]!)
    switch (spec.name) {
      case "brand-focus-ring":
        out(`2px solid ${ref(first)}`)
        break
      case "brand-disabled-bg":
        out(`color-mix(in srgb, ${ref(TEXT_BASE)} 6%, ${ref(BG_BASE)} 94%)`)
        break
      case "brand-pastel-lilac":
      case "brand-pastel-mint":
      case "brand-pastel-sky":
      case "brand-pastel-peach":
      case "brand-pastel-pink":
        out(`color-mix(in srgb, ${ref(first)} 22%, ${ref(BG_BASE)} 78%)`)
        break
      case "brand-tooltip-text": {
        // Tooltip pair: text on contrast background must meet 4.5:1, otherwise swap to base text on base background.
        const r = ratio(v2, first, "v2-background-bg-contrast")
        const ok = r === undefined || r >= TEXT_MIN
        out(ok ? ref(first) : ref(BG_BASE))
        tokens["--brand-tooltip-bg"] = ok ? ref("v2-background-bg-contrast") : ref(TEXT_BASE)
        break
      }
      case "brand-text-muted": {
        const r = ratio(v2, first, BG_BASE)
        out(r === undefined || r >= TEXT_MIN ? ref(first) : base(spec.name))
        break
      }
      case "brand-icon":
      case "brand-control-boundary": {
        const r = ratio(v2, first, BG_BASE)
        out(r === undefined || r >= GRAPHIC_MIN ? ref(first) : base(spec.name))
        break
      }
      default:
        out(ref(first))
    }
  }
  return { tokens, unresolved }
}
