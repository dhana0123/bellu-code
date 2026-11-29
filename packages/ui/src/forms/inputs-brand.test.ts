import { describe, expect, test } from "bun:test"
import { readFileSync } from "node:fs"
import { join } from "node:path"

// Requirements 6.1, 6.2, 6.3, 6.6, 6.7, 6.8 (structural CSS checks plus DOM state attributes).

const read = (path: string) => readFileSync(join(import.meta.dir, path), "utf8").replace(/\/\*[\s\S]*?\*\//g, "")

/** Returns the declaration bodies of every rule whose selector text contains `needle`. */
const exact = (css: string, selector: string) => {
  for (const m of css.matchAll(/([^{}]+)\{([^{}]*)\}/g)) if (m[1]!.trim() === selector) return m[2]!
  return ""
}

const bodies = (css: string, needle: string) => {
  const out: string[] = []
  const re = /([^{}]+)\{([^{}]*)\}/g
  for (const m of css.matchAll(re)) if (m[1]!.replace(/\s+/g, " ").includes(needle)) out.push(m[2]!)
  return out.join("\n")
}

const textInput = read("text-input/text-input.css")
const textarea = read("textarea/textarea.css")
const searchList = read("search-list/search-list.css")
const root = `[data-component="text-input-v2"]`
const area = `[data-component="textarea-v2"]`

describe("default surface (6.1)", () => {
  for (const [name, css, sel] of [
    ["text-input", textInput, `${root} {`],
    ["textarea", textarea, `${area} {`],
  ] as const) {
    test(`${name} uses 1px border, 0px radius, paper background`, () => {
      const body = exact(css, sel.slice(0, -2))
      expect(body).toContain("border: var(--brand-border-width, 1px) solid")
      expect(body).toContain("var(--brand-border-color, var(--v2-border-border-base))")
      expect(body).toContain("border-radius: var(--brand-radius, 0px)")
      expect(body).toContain("background: var(--brand-paper,")
      expect(body).toContain("box-shadow: none")
    })
  }
  test("search-list popover body uses hairline border and 0px radius", () => {
    expect(searchList).toContain("border: var(--brand-border-width, 1px) solid var(--brand-border-color,")
    expect(searchList).toContain("border-radius: var(--brand-radius, 0px)")
  })
  test("no hard-coded rounded radii remain on input roots", () => {
    expect(textInput).not.toMatch(/border-radius:\s*[1-9]\d*px/)
    expect(textarea).not.toMatch(/border-radius:\s*[1-9]\d*px/)
  })
})

describe("borderless inline and invisible states (6.2, 6.3)", () => {
  test("invisible and inline are transparent while unfocused", () => {
    const body = bodies(textInput, `:is([data-surface="invisible"], [data-appearance="inline"]) {`.slice(0, -2))
    expect(body).toContain("border-color: transparent")
    expect(body).toContain("background: transparent")
  })
  test("focus-within restores ink border and focus ring, overriding the transparent border", () => {
    const idx = textInput.indexOf(`:where(:focus-within):not([data-disabled], [data-invalid])`)
    expect(idx).toBeGreaterThan(textInput.indexOf(`[data-appearance="inline"]) {`))
    const body = bodies(textInput, ":where(:focus-within):not([data-disabled], [data-invalid])")
    expect(body).toContain("border-color: var(--text-input-ink)")
    expect(body).toContain("outline-color: var(--v2-border-border-focus)")
  })
  test("ink token resolves to brand ink", () => {
    expect(textInput).toContain("--text-input-ink: var(--brand-ink,")
  })
})

describe("hover (6.4)", () => {
  test("strong border on hover is inside a hover media query and excludes disabled/invalid", () => {
    const media = textInput.indexOf("@media (hover: hover)")
    const strong = textInput.indexOf("--brand-border-color-strong")
    expect(media).toBeGreaterThan(-1)
    expect(strong).toBeGreaterThan(media)
    expect(textInput.slice(media, strong)).toContain("[data-disabled]")
    expect(textInput.slice(media, strong)).toContain("[data-invalid]")
  })
  test("textarea hover uses strong border", () => {
    expect(bodies(textarea, ":where(:hover)")).toContain("border-color: var(--brand-border-color-strong")
  })
})

describe("disabled (6.6)", () => {
  for (const [name, css, sel] of [
    ["text-input", textInput, `${root}:where([data-disabled])`],
    ["textarea", textarea, `${area}:where([data-disabled])`],
  ] as const) {
    test(`${name} disabled uses disabled token and not-allowed cursor`, () => {
      const body = bodies(css, sel.replace(/\s+/g, " "))
      expect(body).toContain("--brand-disabled-bg")
      expect(body).toContain("--brand-disabled-opacity")
      expect(body).toContain("cursor: not-allowed")
    })
  }
})

describe("invalid (6.7, 6.8)", () => {
  test("invalid border uses the error colour and focus keeps the ring", () => {
    expect(bodies(textInput, ":where([data-invalid]):not([data-disabled])")).toContain(
      "border-color: var(--text-input-error)",
    )
    expect(textInput).toContain("--text-input-error: var(--v2-state-fg-danger)")
    expect(bodies(textInput, ":where([data-invalid]:focus-within)")).toContain(
      "outline-color: var(--v2-border-border-focus)",
    )
    expect(bodies(textarea, ":where([data-invalid]):not([data-disabled])")).toContain(
      "border-color: var(--v2-state-fg-danger)",
    )
    expect(bodies(textarea, ":where([data-invalid]:focus-within)")).toContain(
      "outline-color: var(--v2-border-border-focus)",
    )
  })
})
