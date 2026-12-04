import { describe, expect, test } from "bun:test"
import { readFileSync } from "node:fs"
import { join } from "node:path"
// Requirements 9.1, 9.4, 9.9, 9.10, 9.11 (titlebar and session tab structural CSS checks).
const read = (name: string) => readFileSync(join(import.meta.dir, name), "utf8").replace(/\/\*[\s\S]*?\*\//g, "")
const tabNav = read("tab-nav.css")
const titlebar = read("titlebar.css")
const norm = (s: string) => s.replace(/\s+/g, " ").trim()
const bodies = (css: string, selector: string) => {
  const out: string[] = []
  for (const m of css.matchAll(/([^{}]+)\{([^{}]*)\}/g)) if (norm(m[1]!).endsWith(norm(selector))) out.push(m[2]!)
  return out.join("\n")
}

describe("session tabs", () => {
  test("active tab is the Active_Block, also while hovered (9.1)", () => {
    const active = bodies(tabNav, `[data-titlebar-tab][data-active="true"]`)
    expect(active).toContain("--tab-base: var(--brand-active-bg)")
    expect(active).toContain("--tab-overlay: transparent")
    // Hover rules exclude the active tab, so its base never switches to the hover background.
    const hover = tabNav.slice(tabNav.indexOf("@media (hover: hover) {\n  [data-titlebar-tab]:not([data-active"))
    expect(hover).toContain(`[data-titlebar-tab]:not([data-active="true"]):not([data-editing="true"]):hover`)
    expect(hover).not.toMatch(/\[data-titlebar-tab\]:hover[^{]*\{[^}]*--tab-base/)
    expect(bodies(tabNav, `[data-titlebar-tab][data-active="true"] [data-slot="tab-close"] > button`)).toContain(
      "var(--brand-active-text)",
    )
  })

  test("inactive tabs are unfilled and muted (9.2)", () => {
    expect(bodies(tabNav, `[data-titlebar-tab][data-slot="titlebar-tab-item"],\n[data-titlebar-tab-action]`)).toContain(
      "--tab-base: transparent",
    )
    expect(bodies(tabNav, `[data-titlebar-tab]:not([data-active="true"]) [data-slot="tab-title"]`)).toContain(
      "var(--brand-text-muted)",
    )
  })

  test("tabs are square with no shadow (9.4)", () => {
    const body = bodies(tabNav, `[data-titlebar-tab-action]`)
    expect(body).toContain("border-radius: var(--brand-radius)")
    expect(body).toContain("box-shadow: none")
  })

  test("no separators are drawn between tabs", () => {
    expect(bodies(tabNav, `[data-titlebar-tab-slot]::before`)).toContain("display: none !important")
  })
})

describe("titlebar", () => {
  test("is square, shadowless, with a hairline bottom border (9.9)", () => {
    const body = bodies(titlebar, `[data-slot="titlebar-v2"]`)
    expect(body).toContain("border-radius: var(--brand-radius)")
    expect(body).toContain("box-shadow: none")
    expect(body).toContain("border-block-end: var(--brand-border-width) solid var(--brand-border-color)")
  })

  test("when the row moves to the bottom the hairline moves to its top edge", () => {
    const body = bodies(titlebar, `[data-slot="titlebar-v2"].order-last`)
    expect(body).toContain("border-block-end: 0")
    expect(body).toContain("border-block-start: var(--brand-border-width) solid var(--brand-border-color)")
  })

  // Known gap: the titlebar has no window-focus state, so the title is never muted while the window is unfocused.
  test.todo("title is muted while the window is unfocused (9.10)")
  test.todo("title returns to the primary text colour within 150ms of window focus (9.11)")
})
