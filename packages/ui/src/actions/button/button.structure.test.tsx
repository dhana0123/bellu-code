import { afterAll, beforeAll, describe, expect, test } from "bun:test"
import { createRequire } from "node:module"
import { readFileSync } from "node:fs"
import { join } from "node:path"

// Requirements 7.2, 7.11, 7.12, 7.13.
// happy-dom is not a dependency of packages/ui, so it is resolved from packages/app, which pins the same version.
// The Window is installed on globalThis only while this file runs and removed afterwards.

const here = import.meta.dir
const buttonCss = readFileSync(join(here, "button.css"), "utf8")
const iconCss = readFileSync(join(here, "../icon-button/icon-button.css"), "utf8")

type Rule = { selector: string; body: string; media: string | null }

// Flat CSS rule reader: handles @layer wrapper and one level of @media nesting, which is all these files use.
function rules(source: string): Rule[] {
  const css = source.replace(/\/\*[\s\S]*?\*\//g, "").replace(/@import[^;]+;/g, "").replace(/@layer[^{;]*;/g, "")
  const out: Rule[] = []
  const walk = (text: string, media: string | null) => {
    let i = 0
    while (i < text.length) {
      const open = text.indexOf("{", i)
      if (open < 0) break
      let depth = 1
      let j = open + 1
      while (j < text.length && depth > 0) {
        if (text[j] === "{") depth++
        else if (text[j] === "}") depth--
        j++
      }
      const head = text.slice(i, open).trim()
      const body = text.slice(open + 1, j - 1)
      if (head.startsWith("@layer")) walk(body, media)
      else if (head.startsWith("@media")) walk(body, head)
      else out.push({ selector: head.replace(/\s+/g, " "), body, media })
      i = j
    }
  }
  walk(css, null)
  return out
}

const btn = rules(buttonCss)
const icon = rules(iconCss)
const decl = (r: Rule, prop: string) => new RegExp(`(?:^|[;\\s])${prop}\\s*:\\s*([^;]+)`).exec(r.body)?.[1]?.trim()
const radiusOf = (rs: Rule[]) => rs.filter((r) => decl(r, "border-radius") !== undefined)

const variants = [
  "contrast",
  "neutral",
  "outline",
  "ghost",
  "ghost-muted",
  "ghost-faint",
  "danger",
  "ghost-danger",
  "warning",
  "loading",
] as const
const sizes = ["small", "normal", "large"] as const

describe("button.css structure", () => {
  test("radius comes from one brand-token rule on the base selector (0px at every size and variant)", () => {
    const rs = radiusOf(btn)
    expect(rs).toHaveLength(1)
    expect(rs[0].selector).toBe('[data-component="button-v2"]')
    expect(decl(rs[0], "border-radius")).toBe("var(--brand-radius, 0px)")
  })

  test("no size, variant or state rule overrides the radius", () => {
    const overriding = btn.filter((r) => r.selector !== '[data-component="button-v2"]' && /radius/.test(r.body))
    expect(overriding).toEqual([])
    expect(buttonCss).not.toMatch(/border-(top|bottom)-(left|right)-radius/)
  })

  test("every variant and size has a styling rule", () => {
    for (const v of variants.filter((v) => v !== "ghost-danger" || true)) {
      expect(buttonCss).toContain(`[data-variant="${v}"]`)
    }
    for (const s of sizes) expect(buttonCss).toContain(`[data-size="${s}"]`)
  })

  test("disabled shows disabled token and not-allowed cursor", () => {
    const r = btn.find((r) => r.selector.includes(":disabled") && r.selector.includes('[data-disabled]') && decl(r, "cursor"))!
    expect(r).toBeDefined()
    expect(decl(r, "cursor")).toBe("not-allowed")
    expect(decl(r, "opacity")).toBe("var(--brand-disabled-opacity)")
    const filled = btn.find((r) => r.selector.includes("--brand-disabled-bg") || r.body.includes("--brand-disabled-bg"))!
    expect(filled.selector).toContain(":disabled")
  })

  test("hover, pressed and expanded rules never apply to disabled or loading buttons", () => {
    const stateful = btn.filter((r) => /:hover|:active|\[data-state="(hover|pressed)"\]/.test(r.selector) && /background-color/.test(r.body))
    expect(stateful.length).toBeGreaterThan(0)
    for (const r of stateful) {
      expect(r.selector).toContain(":not(:disabled)")
      expect(r.selector).toContain(':not([data-variant="loading"])')
    }
  })

  test("native :hover rule is inside @media (hover: hover)", () => {
    const hov = btn.filter((r) => r.selector.includes(":hover"))
    expect(hov.length).toBeGreaterThan(0)
    for (const r of hov) expect(r.media).toBe("@media (hover: hover)")
  })

  test("loading keeps its width: no width, padding, gap, font or size override", () => {
    const rs = btn.filter((r) => /\[data-variant="loading"\]/.test(r.selector) && !r.selector.includes(":not("))
    expect(rs.length).toBeGreaterThan(0)
    for (const r of rs) expect(r.body).not.toMatch(/\b(width|min-width|max-width|padding|gap|font-size|font-weight|letter-spacing|display|content)\s*:/)
  })

  test("loading ignores pointer activation and shows no focus ring", () => {
    const r = btn.find((r) => r.selector === '[data-component="button-v2"][data-variant="loading"]')!
    expect(decl(r, "pointer-events")).toBe("none")
    const focus = btn.find((r) => r.selector.includes(":focus-visible"))!
    expect(focus.selector).toContain(':not([data-variant="loading"])')
  })
})

describe("icon-button.css structure", () => {
  test("radius is the brand token only", () => {
    const rs = radiusOf(icon)
    expect(rs).toHaveLength(1)
    expect(rs[0].selector).toBe('[data-component="icon-button-v2"]')
    expect(decl(rs[0], "border-radius")).toBe("var(--brand-radius, 0px)")
  })

  test("hit area is at least 24x24 for every size", () => {
    const base = icon.find((r) => r.selector === '[data-component="icon-button-v2"]')!
    expect(decl(base, "min-width")).toBe("24px")
    expect(decl(base, "min-height")).toBe("24px")
    for (const s of sizes) {
      const r = icon.find((r) => r.selector === `[data-component="icon-button-v2"][data-size="${s}"]`)!
      const w = parseInt(decl(r, "width")!)
      const h = parseInt(decl(r, "height")!)
      expect(w).toBeGreaterThanOrEqual(24)
      expect(h).toBeGreaterThanOrEqual(24)
      expect(w).toBe(h)
    }
  })

  test("aria-pressed=true and state=pressed render the Active_Block tokens", () => {
    const r = icon.find((r) => r.selector.includes('[aria-pressed="true"]') && r.selector.includes('[data-state="pressed"]') && decl(r, "color"))!
    expect(decl(r, "background-color")).toBe("var(--brand-active-bg)")
    expect(decl(r, "color")).toBe("var(--brand-active-text)")
  })

  test("hover is pointer-only and excluded for disabled and pressed", () => {
    const r = icon.find((r) => r.selector.includes(":hover"))!
    expect(r.media).toBe("@media (hover: hover)")
    expect(r.selector).toContain(":not(:disabled)")
    expect(r.selector).toContain('[aria-pressed="true"]')
  })

  test("disabled shows not-allowed cursor", () => {
    const r = icon.find((r) => r.selector.includes(":disabled") && decl(r, "cursor"))!
    expect(decl(r, "cursor")).toBe("not-allowed")
    expect(decl(r, "opacity")).toBe("var(--brand-disabled-opacity)")
  })
})

// Plain `bun test` resolves solid-js to its server build, where DOM rendering throws. Run these with
// `bun --conditions=browser test <file>`; otherwise they are skipped.
const clientSolid = !(await import("solid-js/web")).isServer
describe.skipIf(!clientSolid)("button DOM", () => {
  const saved: Record<string, unknown> = {}
  const keys = ["window", "document", "Element", "Node", "HTMLElement", "Event", "MouseEvent", "KeyboardEvent", "SVGElement"]
  let Button: typeof import("./button").Button
  let IconButton: typeof import("../icon-button/icon-button").IconButton
  let win: any

  // Solid delegates click to the document, so elements are attached before interaction.
  const mount = (node: unknown): HTMLElement => {
    const el = typeof node === "function" ? (node as () => HTMLElement)() : (node as HTMLElement)
    document.body.appendChild(el)
    return el
  }

  beforeAll(async () => {
    const { Window } = createRequire("/home/ubuntu/bellucode/packages/app/package.json")("happy-dom")
    win = new Window()
    for (const k of keys) saved[k] = (globalThis as any)[k]
    ;(globalThis as any).window = win
    ;(globalThis as any).document = win.document
    for (const k of keys.slice(2)) (globalThis as any)[k] = win[k]
    Button = (await import("./button")).Button
    IconButton = (await import("../icon-button/icon-button")).IconButton
  })

  afterAll(() => {
    for (const k of keys) {
      if (saved[k] === undefined) delete (globalThis as any)[k]
      else (globalThis as any)[k] = saved[k]
    }
    win?.close?.()
  })

  test("every variant and size renders the matching data attributes", () => {
    for (const v of variants) {
      for (const s of sizes) {
        const el = mount(Button({ variant: v, size: s, children: "Label" }))
        expect(el.getAttribute("data-component")).toBe("button-v2")
        expect(el.getAttribute("data-variant")).toBe(v)
        expect(el.getAttribute("data-size")).toBe(s)
      }
    }
  })

  test("disabled button is natively disabled and ignores clicks", () => {
    let n = 0
    const el = mount(Button({ disabled: true, onClick: () => n++, children: "Go" }))
    expect(el.hasAttribute("disabled")).toBe(true)
    expect(el.hasAttribute("data-disabled")).toBe(true)
    el.click()
    expect(n).toBe(0)
  })

  test("enabled button activates on click", () => {
    let n = 0
    const el = mount(Button({ onClick: () => n++, children: "Go" }))
    el.click()
    expect(n).toBe(1)
  })

  test("loading variant keeps its label and size attributes (width comes from the same size rule)", () => {
    const normal = mount(Button({ variant: "neutral", size: "large", children: "Save" }))
    const loading = mount(Button({ variant: "loading", size: "large", children: "Save" }))
    expect(loading.getAttribute("data-size")).toBe(normal.getAttribute("data-size"))
    expect(loading.textContent).toBe("Save")
  })

  test("loading variant ignores click and keyboard activation but stays focusable", () => {
    let n = 0
    const el = mount(Button({ variant: "loading", onClick: () => n++, children: "Save" }))
    el.focus()
    expect(document.activeElement).toBe(el)
    el.click()
    el.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true }))
    el.dispatchEvent(new KeyboardEvent("keyup", { key: " ", bubbles: true, cancelable: true }))
    expect(n).toBe(0)
    const ready = mount(Button({ variant: "neutral", onClick: () => n++, children: "Save" }))
    ready.click()
    expect(n).toBe(1)
  })

  test("loading is aria-disabled and aria-busy, not natively disabled", () => {
    const el = mount(Button({ variant: "loading", children: "Save" }))
    expect(el.hasAttribute("disabled")).toBe(false)
    expect(el.getAttribute("aria-disabled")).toBe("true")
    expect(el.getAttribute("aria-busy")).toBe("true")
    const other = mount(Button({ variant: "neutral", children: "Save" }))
    expect(other.hasAttribute("aria-disabled")).toBe(false)
    expect(other.hasAttribute("aria-busy")).toBe(false)
  })

  test("icon button keeps a caller-provided accessible name and square size attribute", () => {
    for (const s of sizes) {
      const el = mount(IconButton({ "aria-label": "Close", size: s, icon: "x" }))
      expect(el.getAttribute("aria-label")).toBe("Close")
      expect(el.getAttribute("data-component")).toBe("icon-button-v2")
      expect(el.getAttribute("data-size")).toBe(s)
    }
  })

  test("icon button passes aria-pressed and state through for the Active_Block rule", () => {
    const toggled = mount(IconButton({ "aria-label": "Bold", "aria-pressed": true }))
    expect(toggled.getAttribute("aria-pressed")).toBe("true")
    const pressed = mount(IconButton({ "aria-label": "Bold", state: "pressed" }))
    expect(pressed.getAttribute("data-state")).toBe("pressed")
  })

  test("disabled icon button ignores clicks", () => {
    let n = 0
    const el = mount(IconButton({ "aria-label": "Close", disabled: true, onClick: () => n++ }))
    el.click()
    expect(n).toBe(0)
  })
})
