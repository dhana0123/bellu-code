import { describe, expect, test } from "bun:test"
import { contrastRatio } from "../color"
import type { DesktopTheme, HexColor, ResolvedV2Theme } from "../types"
import { BRAND_TOKEN_SPECS, resolveBrandTokens, resolveThemeV2, resolveThemeVariantV2, themeV2ToCss } from "./resolve"

const theme: DesktopTheme = await Bun.file(new URL("../themes/oc-2.json", import.meta.url)).json()

describe("icon emphasis", () => {
  test.each(["light", "dark"] as const)("OC-2 %s icons increase in contrast from faint to base", (mode) => {
    expectIconEmphasis(resolveThemeV2(theme)[mode])
  })

  test.each([false, true])("custom theme fallbacks preserve icon emphasis (dark: %s)", (dark) => {
    expectIconEmphasis(resolveThemeVariantV2({ ...theme[dark ? "dark" : "light"], v2Overrides: undefined }, dark))
  })
})

describe("contrast icon-button tokens", () => {
  test("OC-2 dark mode uses a light background and an inverse icon matching the base surface", () => {
    const tokens = resolveThemeV2(theme).dark
    expect(tokens["v2-background-bg-icon-button-contrast"]).toBe("var(--v2-grey-400)")
    expect(tokens["v2-grey-400"]).toBe("#dbdbdbff")
    expect(tokens["v2-icon-icon-inverse"]).toBe(tokens["v2-background-bg-base"])
    expect(tokens["v2-grey-1100"]).toBe("#161616ff")
    expect(tokens["v2-background-bg-contrast"]).toBe("var(--v2-grey-700)")
    expect(tokens["v2-text-text-contrast"]).toBe("var(--v2-grey-50)")
  })

  test("OC-2 light mode retains the existing contrast background and foreground", () => {
    const tokens = resolveThemeV2(theme).light
    expect(tokens["v2-background-bg-icon-button-contrast"]).toBe("var(--v2-background-bg-contrast)")
    expect(tokens["v2-background-bg-contrast"]).toBe("var(--v2-grey-1000)")
    expect(tokens["v2-text-text-contrast"]).toBe("var(--v2-grey-50)")
  })

  test.each([false, true])("custom themes without the new token receive a fallback (dark: %s)", (dark) => {
    const tokens = resolveThemeVariantV2({ ...theme.dark, v2Overrides: undefined }, dark)
    expect(tokens["v2-background-bg-icon-button-contrast"]).toBe(
      dark ? "var(--v2-grey-400)" : "var(--v2-background-bg-contrast)",
    )
    expect(themeV2ToCss(tokens)).toContain(
      `--v2-background-bg-icon-button-contrast: ${tokens["v2-background-bg-icon-button-contrast"]};`,
    )
  })

  test("custom themes can override the icon-button background independently", () => {
    const tokens = resolveThemeVariantV2(
      {
        ...theme.dark,
        v2Overrides: { ...theme.dark.v2Overrides, "v2-background-bg-icon-button-contrast": "#dddddd" },
      },
      true,
    )

    expect(tokens["v2-background-bg-icon-button-contrast"]).toBe("#dddddd")
    expect(tokens["v2-background-bg-contrast"]).toBe("var(--v2-grey-700)")
  })
})

describe("input elevation", () => {
  test.each([
    {
      mode: "light",
      input:
        "0px 1px 1.5px 0px var(--v2-alpha-dark-10), 0px 0px 0px 0.5px var(--v2-alpha-dark-14), 0px 0px 0px 0px var(--v2-alpha-dark-0)",
      button:
        "0px 1px 1.5px 0px var(--v2-alpha-dark-10), 0px 0px 0px 0.5px var(--v2-alpha-dark-14), 0px 0px 0px 0px var(--v2-alpha-dark-0)",
    },
    {
      mode: "dark",
      input:
        "0px 1px 2px 0px var(--v2-alpha-dark-0), 0px 0px 0px 0.5px var(--v2-alpha-light-16), 0px -0.5px 0px 0px var(--v2-alpha-light-6)",
      button:
        "0px 1px 2px 0px var(--v2-alpha-dark-40), 0px 0px 0px 0.5px var(--v2-alpha-light-20), 0px -0.5px 0px 0px var(--v2-alpha-light-10)",
    },
  ] as const)(
    "$mode matches Figma in OC-2 and custom-theme fallbacks without changing buttons",
    ({ mode, input, button }) => {
      for (const tokens of [
        resolveThemeV2(theme)[mode],
        resolveThemeVariantV2({ ...theme[mode], v2Overrides: undefined }, mode === "dark"),
      ]) {
        expect(tokens["v2-elevation-input"]).toBe(input)
        expect(tokens["v2-elevation-button-neutral"]).toBe(button)
      }
    },
  )
})

function expectIconEmphasis(tokens: ResolvedV2Theme) {
  // SAFETY: these resolved background/icon color tokens are hex colors or references to other hex color tokens.
  const resolve = (value: string): HexColor =>
    value.startsWith("var(--") ? resolve(tokens[value.slice(6, -1)]) : (value as HexColor)

  const background = resolve(tokens["v2-background-bg-base"])
  const contrast = (role: string) => contrastRatio(resolve(tokens[`v2-icon-icon-${role}`]), background)
  expect(contrast("faint")).toBeLessThan(contrast("muted"))
  expect(contrast("muted")).toBeLessThan(contrast("base"))
}

describe("resolveBrandTokens", () => {
  const names = BRAND_TOKEN_SPECS.map((s) => `--${s.name}`)

  test("emits a non-empty value for every Brand_Token with nothing unresolved for oc-2", () => {
    for (const mode of ["light", "dark"] as const) {
      const out = resolveBrandTokens(resolveThemeV2(theme)[mode], mode)
      expect(out.unresolved).toEqual([])
      for (const name of names) expect(out.tokens[name]).toBeTruthy()
    }
  })

  test("substitutes the oc-2 value for the active scheme and records the token when a source key is missing", () => {
    for (const mode of ["light", "dark"] as const) {
      const v2 = { ...resolveThemeV2(theme)[mode] }
      delete v2["v2-overlay-simple-overlay-hover"]
      const out = resolveBrandTokens(v2, mode)
      expect(out.unresolved).toEqual(["brand-hover-bg"])
      expect(out.tokens["--brand-hover-bg"]).toBe(mode === "light" ? "#eef1ec" : "#1d1f1c")
    }
  })

  test("falls back to base text when the muted text pair is below 4.5:1, leaving theme values unchanged", () => {
    const v2: ResolvedV2Theme = {
      ...resolveThemeV2(theme).light,
      "v2-background-bg-base": "#ffffffff",
      "v2-text-text-muted": "#dddddd",
    }
    const before = { ...v2 }
    const out = resolveBrandTokens(v2, "light")
    expect(out.tokens["--brand-text-muted"]).toBe("var(--v2-text-text-base)")
    expect(v2).toEqual(before)
  })

  test("keeps the preferred icon token at 3:1 or better and falls back below it", () => {
    const base = resolveThemeV2(theme).light
    const ok = resolveBrandTokens({ ...base, "v2-icon-icon-muted": "#767676" }, "light")
    expect(ok.tokens["--brand-icon"]).toBe("var(--v2-icon-icon-muted)")
    const bad = resolveBrandTokens({ ...base, "v2-icon-icon-muted": "#cccccc" }, "light")
    expect(bad.tokens["--brand-icon"]).toBe("var(--v2-text-text-base)")
  })

  test("is a pure function of its input", () => {
    const v2 = resolveThemeV2(theme).dark
    expect(resolveBrandTokens(v2, "dark")).toEqual(resolveBrandTokens(v2, "dark"))
  })
})
