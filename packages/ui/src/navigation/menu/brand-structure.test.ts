import { describe, expect, test } from "bun:test"
import { readFileSync } from "node:fs"

/** Structural checks on the --brand-* migration of menu, select and popover styles (Requirements 4.4 to 4.7). */
const read = (path: string) => readFileSync(new URL(path, import.meta.url), "utf8")
const menu = read("./menu.css")
const select = read("../../forms/select/select.css")
const popover = read("../../components/popover.css")

/** Body of the first rule whose selector text starts with `selector`, found by brace matching (nested rules included). */
function block(css: string, selector: string, from = 0) {
  const start = css.indexOf(selector + " {", from)
  if (start < 0) throw new Error(`selector not found: ${selector}`)
  const open = css.indexOf("{", start)
  let depth = 0
  for (let i = open; i < css.length; i++) {
    if (css[i] === "{") depth++
    if (css[i] === "}" && --depth === 0) return css.slice(open + 1, i)
  }
  throw new Error(`unbalanced: ${selector}`)
}
/** Declarations directly in a body (nested rules removed). */
function own(body: string) {
  let out = ""
  let depth = 0
  for (const ch of body) {
    if (ch === "{") depth++
    else if (ch === "}") depth--
    else if (depth === 0) out += ch
  }
  return out
}

describe("menu item states", () => {
  const item = block(menu, '[data-component="menu-v2-item"]')

  test("selected item is an Active_Block and keeps its check mark visible", () => {
    const selected = block(item, '&[data-checked],\n  &[data-selected]')
    expect(selected).toContain("background: var(--brand-active-bg)")
    expect(selected).toContain("--menu-v2-fg: var(--brand-active-text)")
    expect(selected).toContain("--menu-v2-icon: var(--brand-active-text)")
    // Only unchecked items hide the indicator svg.
    expect(item).toContain('[data-slot="menu-v2-item-indicator"]:not([data-checked]) > svg')
    expect(item).not.toMatch(/\[data-checked\][^{]*\[data-slot="menu-v2-item-indicator"\][^{]*svg\s*{[^}]*visibility:\s*hidden/)
  })

  test("highlighted item gets hover fill plus focus ring, and disabled items are excluded", () => {
    const highlighted = block(item, "&[data-highlighted]:not([data-disabled])")
    expect(highlighted).toContain("background: var(--menu-v2-hover)")
    expect(highlighted).toContain("outline: var(--brand-focus-ring)")
  })

  test("selected and highlighted stays an Active_Block (hover fill resolves to active fill)", () => {
    const selected = block(item, '&[data-checked],\n  &[data-selected]')
    expect(selected).toContain("--menu-v2-hover: var(--brand-active-bg)")
    // The selected rule comes after the highlighted rule so it wins at equal specificity.
    expect(item.indexOf("&[data-checked],")).toBeGreaterThan(item.indexOf("&[data-highlighted]"))
  })

  test("hover fill is only applied inside (hover: hover) and never to disabled items", () => {
    const hover = block(item, "@media (hover: hover)")
    expect(hover).toContain("&:hover:not([data-disabled])")
  })

  test("disabled items ignore the pointer, dim with the brand opacity and show not-allowed", () => {
    const disabled = block(item, "&[data-disabled]")
    expect(disabled).toContain("pointer-events: none")
    expect(disabled).toContain("opacity: var(--brand-disabled-opacity)")
    expect(disabled).toContain("cursor: not-allowed")
  })

  test("items are square", () => {
    expect(own(item)).toContain("border-radius: var(--brand-radius)")
  })
})

describe("menu separator and group label", () => {
  test("separator is a hairline in the brand border colour", () => {
    const sep = block(menu, '[data-slot="menu-v2-separator"]')
    expect(sep).toContain("height: 1px")
    expect(sep).toContain("background: var(--brand-border-color)")
  })

  test("group label is unfilled, borderless and not uppercased", () => {
    const label = block(menu, '[data-slot="menu-v2-group-label"]')
    expect(label).toContain("background: none")
    expect(label).toContain("border: 0")
    expect(label).toContain("text-transform: none")
    expect(label).not.toMatch(/box-shadow/)
  })

  test("standard appearance keeps the same separator and label treatment", () => {
    const standard = block(menu, '[data-component="menu-v2-content"][data-appearance="standard"]')
    expect(block(standard, '[data-slot="menu-v2-separator"]')).toContain("background: var(--brand-border-color)")
    expect(block(standard, '[data-slot="menu-v2-group-label"]')).not.toMatch(/background:\s*(?!none)|text-transform:\s*uppercase/)
  })
})

describe("menu, select and popover surfaces", () => {
  const surfaces: [string, string][] = [
    ["menu", own(block(menu, '[data-component="menu-v2-content"]'))],
    ["select", block(select, '[data-component="menu-v2-content"][data-slot="select-v2-content"]')],
    ["popover", own(block(popover, '[data-component="popover-content"]'))],
  ]
  test.each(surfaces)("%s surface uses brand border, radius, paper and hairline elevation", (_, css) => {
    expect(css).toContain("border: var(--brand-border-width) solid var(--brand-border-color)")
    expect(css).toContain("border-radius: var(--brand-radius)")
    expect(css).toContain("box-shadow: var(--brand-elevation)")
    expect(css).toMatch(/background(-color)?: var\(--brand-paper/)
  })

  test("popover arrow is filled with the paper colour", () => {
    expect(popover).toMatch(/\[data-slot="popover-arrow"\]\s*{\s*fill: var\(--brand-paper/)
  })
})

describe("select option states", () => {
  test("selected option is an Active_Block with a visible check mark", () => {
    const sel = '[data-slot="select-v2-listbox"] [data-component="menu-v2-item"][data-selected]'
    expect(block(select, sel)).toContain("background: var(--brand-active-bg)")
    expect(block(select, sel)).toContain("--menu-v2-hover: var(--brand-active-bg)")
    expect(select).toMatch(/\[data-selected\]\s*\[data-slot="menu-v2-item-indicator"\]\s*svg\s*{\s*visibility: visible/)
    expect(select).toMatch(/:not\(\[data-selected\]\)\s*\[data-slot="menu-v2-item-indicator"\]\s*svg\s*{\s*visibility: hidden/)
  })

  test("select reuses the menu item stylesheet so highlight and disabled rules are shared", () => {
    expect(select).toContain('@import "../../navigation/menu/menu.css"')
  })
})
