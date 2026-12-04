import { describe, expect, test } from "bun:test"
import { readFileSync } from "node:fs"
import { join } from "node:path"

// Requirements 6.3, 6.6, 6.7, 6.8, 6.12 (composer structural CSS checks).

const css = readFileSync(join(import.meta.dir, "editor.css"), "utf8").replace(/\/\*[\s\S]*?\*\//g, "")
const src = readFileSync(join(import.meta.dir, "editor.tsx"), "utf8")

const bodies = (needle: string) => {
  const out: string[] = []
  for (const m of css.matchAll(/([^{}]+)\{([^{}]*)\}/g)) if (m[1]!.replace(/\s+/g, " ").includes(needle)) out.push(m[2]!)
  return out.join("\n")
}

const base = `[data-component="composer"]:not([data-dock-border-underlay="true"]) {`

describe("composer brand surface", () => {
  test("has 0px radius and paper background", () => {
    const body = bodies(`[data-component="composer"] {`.slice(0, -2))
    expect(body).toContain("border-radius: var(--brand-radius, 0px)")
    expect(body).toContain("background: var(--brand-paper,")
  })

  test("draws a 1px border unless the dock underlays it", () => {
    expect(css).toContain(base)
    const body = bodies(base.slice(0, -2))
    expect(body).toContain("border-width: var(--brand-border-width, 1px)")
    expect(body).toContain("border-color: var(--brand-border-color,")
  })

  test("hover uses strong border inside a hover media query, excluding disabled and invalid", () => {
    const strong = css.indexOf("--brand-border-color-strong")
    const media = css.lastIndexOf("@media", strong)
    expect(media).toBeGreaterThan(-1)
    expect(css.slice(media, strong)).toContain("(hover: hover)")
    const rule = css.slice(media, css.indexOf("}", strong))
    expect(rule).toContain("[data-disabled]")
    expect(rule).toContain("[data-invalid]")
    expect(rule).toContain(":hover")
    expect(rule).toContain("--brand-border-color-strong")
  })

  test("focus-within shows ink border and focus ring", () => {
    const body = bodies(`:focus-within {`.slice(0, -2)).split("\n").join(" ")
    expect(body).toContain("border-color: var(--brand-ink,")
    expect(body).toContain("outline-color: var(--v2-border-border-focus)")
  })

  test("invalid uses the error colour", () => {
    expect(bodies(`[data-component="composer"][data-invalid]`)).toContain("border-color: var(--v2-state-fg-danger)")
  })

  test("disabled uses the disabled token and not-allowed cursor", () => {
    const body = bodies(`[data-component="composer"][data-disabled]`)
    expect(body).toContain("--brand-disabled-bg")
    expect(body).toContain("cursor: not-allowed")
  })

  test("component renders data-disabled from props.disabled", () => {
    expect(src).toContain(`data-disabled={props.disabled ? "" : undefined}`)
  })
})
