import type { DesktopTheme } from "./types"

/** Palette entries every custom theme variant must define. */
export const REQUIRED_PALETTE_ENTRIES = [
  "neutral",
  "ink",
  "primary",
  "accent",
  "success",
  "warning",
  "error",
  "info",
  "interactive",
] as const

/** Seed entries a seed-based variant must define; seeds have no `ink` or `accent`. */
const REQUIRED_SEED_ENTRIES = REQUIRED_PALETTE_ENTRIES.filter((key) => key !== "ink" && key !== "accent")

export class ThemeRegistrationError extends Error {
  readonly missingEntries: string[]
  constructor(readonly themeId: string, missingEntries: string[]) {
    super(`Theme "${themeId}" is missing palette entries: ${missingEntries.join(", ")}`)
    this.name = "ThemeRegistrationError"
    this.missingEntries = missingEntries
  }
}

const present = (value: unknown) => typeof value === "string" && value.trim() !== ""

/** Lists missing entries as `light.ink`, `dark.accent`, in a stable order. Pure. */
export function missingThemeEntries(theme: DesktopTheme): string[] {
  const missing: string[] = []
  for (const mode of ["light", "dark"] as const) {
    const variant = theme[mode] as DesktopTheme["light"] | undefined
    const source = (variant?.palette ?? variant?.seeds) as Record<string, unknown> | undefined
    const required = variant?.palette || !variant?.seeds ? REQUIRED_PALETTE_ENTRIES : REQUIRED_SEED_ENTRIES
    for (const key of required) if (!present(source?.[key])) missing.push(`${mode}.${key}`)
  }
  return missing
}

/** Throws `ThemeRegistrationError` before the caller changes any state. */
export function assertThemeRegistrable(theme: DesktopTheme): void {
  const missing = missingThemeEntries(theme)
  if (missing.length > 0) throw new ThemeRegistrationError(theme.id, missing)
}
