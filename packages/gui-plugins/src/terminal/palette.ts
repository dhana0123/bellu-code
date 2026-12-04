import { mixColors, withAlpha } from "@bellucode/ui/theme/color"
import type { HexColor } from "@bellucode/ui/theme/types"

/** The terminal colours the emulator accepts: surface colours plus the 16 ANSI slots. */
export type TerminalPalette = {
  background: string
  foreground: string
  cursor: string
  selectionBackground: string
  black: string
  red: string
  green: string
  yellow: string
  blue: string
  magenta: string
  cyan: string
  white: string
  brightBlack: string
  brightRed: string
  brightGreen: string
  brightYellow: string
  brightBlue: string
  brightMagenta: string
  brightCyan: string
  brightWhite: string
}

export type PaletteInput = {
  readonly mode: "light" | "dark"
  readonly background: string
  readonly foreground: string
  /** Resolved theme tokens (hex values). Missing or non-hex entries are treated as absent. */
  readonly tokens: Readonly<Record<string, string | undefined>>
}

const ANSI = ["black", "red", "green", "yellow", "blue", "magenta", "cyan", "white"] as const

const isHex = (value: string | undefined): value is HexColor =>
  value !== undefined && /^#([0-9a-fA-F]{6}|[0-9a-fA-F]{3})$/.test(value.trim())

const full = (value: HexColor): HexColor => {
  const hex = value.trim()
  if (hex.length === 4) return `#${hex[1]}${hex[1]}${hex[2]}${hex[2]}${hex[3]}${hex[3]}` as HexColor
  return hex as HexColor
}

const pick = (tokens: PaletteInput["tokens"], keys: readonly string[]): HexColor | undefined => {
  for (const key of keys) {
    const value = tokens[key]
    if (isHex(value)) return full(value)
  }
}

/**
 * Derives the terminal palette from theme tokens. Explicit `ansi-<name>` / `ansi-bright-<name>` tokens win; without
 * them, red, green, yellow, blue come from the status and interactive hues, magenta and cyan are mixes of those
 * hues, and the neutral slots come from the background and foreground.
 */
export function deriveTerminalPalette(input: PaletteInput): TerminalPalette {
  const { tokens, mode } = input
  const background = isHex(input.background) ? full(input.background) : (mode === "dark" ? "#191515" : "#fcfcfc")
  const foreground = isHex(input.foreground) ? full(input.foreground) : (mode === "dark" ? "#d4d4d4" : "#211e1e")
  const dark = mode === "dark"

  const red = pick(tokens, ["icon-critical-base", "icon-diff-delete-base"]) ?? (dark ? "#f87171" : "#c0392b")
  const green = pick(tokens, ["icon-success-base", "icon-diff-add-base"]) ?? (dark ? "#4ade80" : "#2e7d32")
  const yellow = pick(tokens, ["icon-warning-base"]) ?? (dark ? "#facc15" : "#a16207")
  const blue = pick(tokens, ["icon-interactive-base", "icon-info-base"]) ?? (dark ? "#60a5fa" : "#1d4ed8")
  const accent = pick(tokens, ["icon-accent-base", "icon-brand-base"])
  const info = pick(tokens, ["icon-info-base"]) ?? blue

  const base: Record<(typeof ANSI)[number], HexColor> = {
    black: mixColors(background, foreground, dark ? 0.1 : 0.9),
    red,
    green,
    yellow,
    blue,
    magenta: mixColors(blue, red, 0.5),
    cyan: mixColors(info, green, 0.5),
    white: mixColors(background, foreground, dark ? 0.8 : 0.2),
  }
  if (accent && accent !== foreground) base.magenta = mixColors(accent, red, 0.35)

  const out: Record<string, string> = {}
  for (const name of ANSI) {
    const normal = pick(tokens, [`ansi-${name}`]) ?? base[name]
    out[name] = normal
    const bright = pick(tokens, [`ansi-bright-${name}`])
    // Bright variants move toward the foreground in dark themes and toward the background's opposite in light ones.
    out[`bright${name[0].toUpperCase()}${name.slice(1)}`] =
      bright ?? mixColors(normal, name === "black" ? foreground : dark ? "#ffffff" : "#000000", name === "black" ? 0.35 : 0.18)
  }
  out.brightWhite = pick(tokens, ["ansi-bright-white"]) ?? mixColors(out.white as HexColor, foreground, 0.6)

  return {
    background,
    foreground,
    cursor: foreground,
    selectionBackground: withAlpha(foreground, dark ? 0.25 : 0.2),
    ...(out as Pick<TerminalPalette, (typeof ANSI)[number] | `bright${Capitalize<(typeof ANSI)[number]>}`>),
  }
}
