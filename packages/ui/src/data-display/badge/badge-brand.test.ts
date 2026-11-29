import { describe, expect, test } from "bun:test"
import { readFileSync } from "node:fs"
import { join } from "node:path"

// Feature: bellu-brand-ui-consistency, Task 10.2: badge and tag structure
// **Validates: Requirements 10.2, 10.6, 10.8**
const css = readFileSync(join(import.meta.dir, "badge.css"), "utf8")
const tsx = readFileSync(join(import.meta.dir, "badge.tsx"), "utf8")

const rules = [...css.matchAll(/([^{}]+)\{([^}]*)\}/g)].map((m) => ({ sel: m[1].trim(), body: m[2] }))
const rule = (sel: string) => rules.filter((r) => r.sel === sel).map((r) => r.body).join("\n")
const base = rule('[data-component="tag"]')
const pastels = ["lilac", "mint", "sky", "peach", "pink"]
const existing = ["neutral", "accent", "subtle"]

describe("badge brand structure", () => {
  test("base rule uses brand radius and 1px hairline border token", () => {
    expect(base).toContain("border-radius: var(--brand-radius, 0px)")
    expect(base).toMatch(/border:\s*var\(--brand-border-width, 1px\) solid var\(--brand-border-color/)
  })

  test("standard appearance keeps brand radius", () => {
    expect(rule('[data-component="tag"][data-appearance="standard"]')).toContain("border-radius: var(--brand-radius, 0px)")
  })

  for (const p of pastels) {
    test(`${p} variant uses its pastel token, ink text and hairline border`, () => {
      const body = rule(`[data-component="tag"][data-variant="${p}"]`)
      expect(body).toContain(`background: var(--brand-pastel-${p})`)
      expect(body).toContain("color: var(--brand-ink)")
      expect(body).toMatch(/border:\s*var\(--brand-border-width, 1px\) solid var\(--brand-border-color/)
    })
  }

  test("accent, subtle and neutral variants keep a brand border colour", () => {
    expect(rule('[data-component="tag"][data-variant="accent"]')).toContain("border-color: var(--brand-border-color")
    expect(rule('[data-component="tag"][data-variant="subtle"]')).toContain("border-color: var(--brand-border-color")
    expect(rule('[data-component="tag"][data-appearance="standard"][data-variant="neutral"]')).toContain(
      "solid var(--brand-border-color",
    )
  })

  test("truncates to one line with ellipsis, keeping border box", () => {
    expect(base).toContain("white-space: nowrap")
    expect(base).toContain("overflow: hidden")
    expect(base).toContain("text-overflow: ellipsis")
    expect(base).toContain("max-width: 100%")
    expect(base).toContain("min-width: 0")
    expect(base).toContain("box-sizing: border-box")
    const child = rule('[data-component="tag"] > *')
    expect(child).toContain("text-overflow: ellipsis")
    expect(child).toContain("white-space: nowrap")
  })

  test("variant union keeps every existing and pastel variant", () => {
    const union = tsx.match(/variant\?:\s*([^\n]+)/)?.[1] ?? ""
    for (const v of [...existing, ...pastels]) expect(union).toContain(`"${v}"`)
  })

  test("appearance union and defaults unchanged", () => {
    expect(tsx).toMatch(/appearance\?:\s*"standard"\s*\|\s*"compact"/)
    expect(tsx).toContain('data-component="tag"')
    expect(tsx).toContain('split.appearance ?? "compact"')
    expect(tsx).toContain('split.variant ?? "neutral"')
    expect(tsx).toContain("extends ComponentProps<\"span\">")
  })

  test("existing high-contrast attribute styling retained", () => {
    expect(css).toContain('[data-component="tag"][data-high-contrast]')
  })
})
