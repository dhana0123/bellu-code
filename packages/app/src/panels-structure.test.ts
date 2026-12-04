import { describe, expect, test } from "bun:test"
import { readFileSync } from "node:fs"
import { join } from "node:path"

/**
 * Structural tests for Requirement 12 in packages/app: Side_Panel classes and settings-list rows.
 * **Validates: Requirements 12.1, 12.4**
 */
const read = (rel: string) => readFileSync(join(import.meta.dir, rel), "utf8")

describe("side panels", () => {
  for (const file of ["runtime/plugin/side-region.tsx", "session/screen.tsx"]) {
    test(`${file} docked panel uses rounded-none, 1px hairline border and base background`, () => {
      const src = read(file)
      const panel = src.split("\n").find((l) => l.includes("rounded-none") && l.includes("bg-v2-background-bg-base"))
      expect(panel).toBeDefined()
      expect(panel).toContain("border-[var(--brand-border-color)]")
      expect(panel).toMatch(/\bborder\b/)
    })
    test(`${file} has no shadow or rounded radius on class strings`, () => {
      const src = read(file)
      const bad = src.split("\n").filter((l) => /class="[^"]*(?<![\w-])(shadow(-[\w[\]()-]+)?|rounded(?!-none)(-[\w[\]()-]+)?)(?![\w-])[^"]*"/.test(l))
      expect(bad).toEqual([])
    })
  }
})

describe("settings-list rows", () => {
  const css = read("settings/settings.css")
  const rule = (sel: string) => {
    const at = css.indexOf(`\n${sel} {`)
    expect(at).toBeGreaterThan(-1)
    return css.slice(css.indexOf("{", at), css.indexOf("}", at))
  }
  test("row separator is a 1px hairline in the border token", () => {
    const row = rule('[data-component="settings-row"]')
    expect(row).toContain("border-bottom: 1px solid var(--brand-border-color)")
    expect(rule('[data-component="settings-row"]:last-child')).toContain("border-bottom: none")
  })
  test("list container has no shadow and zero brand radius", () => {
    const list = rule('[data-component="settings-list"]')
    expect(list).toContain("box-shadow: none")
    expect(list).toContain("var(--brand-radius, 0px)")
    expect(list).toContain("1px solid var(--brand-border-color)")
  })
  test("documents gap: settings-row has no hover/active (current item) styling", () => {
    expect(css).not.toMatch(/\[data-component="settings-row"\][^{]*:hover/)
  })
  test("documents gap: legacy 0.5px non-brand separators remain in settings.css", () => {
    expect(css).toContain("0.5px solid var(--v2-border-border-base)")
  })
})
