import { describe, expect, test } from "bun:test"
import { readFileSync } from "node:fs"
import { join } from "node:path"

/**
 * Structural tests (CSS text) for Requirement 12: list rows, file tree nodes and the resize handle.
 * **Validates: Requirements 12.3, 12.6, 12.7**
 */
const read = (rel: string) => readFileSync(join(import.meta.dir, rel), "utf8")
const list = read("./list.css")
const tree = read("../styles/file-tree.css").replace(/\s*\n\s*/g, " ")
const handle = read("./resize-handle.css")
const resizeTsx = read("./resize-handle.tsx")

/** Body of the first `{...}` block that follows `selector` (brace matched). */
function block(css: string, selector: string, from = 0): string {
  const at = css.indexOf(selector, from)
  if (at < 0) throw new Error(`selector not found: ${selector}`)
  const open = css.indexOf("{", at)
  let depth = 0
  for (let i = open; i < css.length; i++) {
    if (css[i] === "{") depth++
    else if (css[i] === "}" && --depth === 0) return css.slice(open + 1, i)
  }
  throw new Error("unbalanced")
}

describe("list rows", () => {
  const item = block(list, '[data-slot="list-item"] {')
  test("row separators are 1px hairlines in the border token", () => {
    const divider = block(list, '[data-slot="list-item-divider"] {')
    expect(divider).toContain("height: 1px")
    expect(divider).toContain("var(--brand-border-color)")
  })
  test("no soft shadow on list.css", () => {
    expect(list).not.toMatch(/box-shadow\s*:\s*(?!none)/)
  })
  test("non-current rows take the hover token", () => {
    const hover = block(item, '&:hover:not([data-active="true"])')
    expect(hover).toContain("background: var(--brand-hover-bg)")
  })
  test("current row is an Active_Block, hovered or not, with identical declarations", () => {
    const sel = item.indexOf('&[data-active="true"],')
    expect(sel).toBeGreaterThan(-1)
    expect(item.slice(sel, item.indexOf("{", sel))).toContain('&[data-active="true"]:hover')
    const active = block(item, '&[data-active="true"],')
    expect(active).toContain("background: var(--brand-active-bg)")
    expect(active).toContain("color: var(--brand-active-text)")
    expect(active).toContain("border-radius: var(--brand-radius, 0px)")
  })
  test("hover rule never overrides the active row", () => {
    expect(item).toContain(':hover:not([data-active="true"])')
  })
  test("rows show the focus ring", () => {
    expect(block(item, "&:focus-visible")).toContain("var(--brand-focus-ring)")
  })
})

describe("file tree nodes", () => {
  const row = '[data-component="file-tree-v2"] [data-slot="file-tree-v2-row"]'
  test("unselected hover uses the hover token", () => {
    const rule = block(tree, `${row}:is(:hover, [data-item-context-hover="true"]):not([data-selected])`)
    expect(rule).toContain("background-color: var(--brand-hover-bg)")
  })
  test("selected node is an Active_Block, including :hover", () => {
    const at = tree.indexOf(`${row}[data-selected],`)
    expect(at).toBeGreaterThan(-1)
    expect(tree.slice(at, tree.indexOf("{", at))).toContain(`${row}[data-selected]:hover`)
    const rule = block(tree, `${row}[data-selected],`)
    expect(rule).toContain("background-color: var(--brand-active-bg)")
    expect(rule).toContain("color: var(--brand-active-text)")
  })
  test("row radius uses the brand token and focus ring is applied", () => {
    expect(block(tree, `${row} {`)).toContain("border-radius: var(--brand-radius, 0px)")
    expect(block(tree, `${row}:focus-visible`)).toContain("var(--brand-focus-ring)")
  })
})

describe("resize handle", () => {
  test("horizontal hit area is 8px with a 1px hairline in the border token", () => {
    const horizontal = block(handle, '&:where([data-direction="horizontal"])')
    expect(horizontal).toContain("width: 8px")
    expect(block(horizontal, "&::after")).toContain("width: 1px")
  })
  test("vertical hit area is 8px with a 1px hairline", () => {
    const vertical = block(handle, '&:where([data-direction="vertical"])')
    expect(vertical).toContain("height: 8px")
    expect(block(vertical, "&::after")).toContain("height: 1px")
  })
  test("hairline uses the border token and has no radius or shadow", () => {
    const after = block(handle, "&::after")
    expect(after).toContain("background-color: var(--brand-border-color)")
    expect(after).toContain("border-radius: 0")
    expect(handle).not.toContain("box-shadow")
  })
  test("focus-visible renders the focus ring token", () => {
    expect(block(handle, "&:focus-visible")).toContain("var(--brand-focus-ring)")
  })
  // Requirement 12.10 gap: the CSS ring only shows if the element can take keyboard focus.
  test.todo("GAP 12.10: resize-handle.tsx should be focusable (tabIndex) so the focus ring can ever render")
  test("documents gap: handle has no tabIndex", () => {
    expect(/tabIndex|tabindex/.test(resizeTsx)).toBe(false)
  })
})
