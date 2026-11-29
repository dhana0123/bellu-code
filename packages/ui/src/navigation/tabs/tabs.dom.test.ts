/**
 * Tabs brand structure (Requirements 9.1, 9.6, 9.7) and keyboard behaviour under happy-dom.
 * Structural checks read the CSS text; DOM checks run the real Kobalte tabs.
 */
import { afterEach, beforeAll, describe, expect, test } from "bun:test"
import { readFileSync } from "node:fs"
import { join } from "node:path"
import { importCompiled, runIsolated, settle, sharedRegistry } from "../../test-support/overlay-dom"

const css = readFileSync(join(import.meta.dir, "tabs-current.css"), "utf8").replace(/\/\*[\s\S]*?\*\//g, "")
const norm = (s: string) => s.replace(/\s+/g, " ").trim()
/** Declaration bodies of every rule whose selector, whitespace-normalised, contains `needle`. */
const bodies = (needle: string) => {
  const out: string[] = []
  for (const m of css.matchAll(/([^{}]+)\{([^{}]*)\}/g)) if (norm(m[1]!).includes(norm(needle))) out.push(m[2]!)
  return out.join("\n")
}

describe("tabs-v2 structure", () => {
  const wrapper = `[data-component="tabs-v2"] [data-slot="tabs-v2-trigger-wrapper"]`
  const selected = `${wrapper}:has([data-selected])`

  test("selected tab is an Active_Block with no hover-dependent rule overriding it (9.1)", () => {
    const body = bodies(`${selected} {`.slice(0, -2))
    expect(body).toMatch(/background-color:\s*var\(--brand-active-bg\)/)
    expect(body).toMatch(/color:\s*var\(--brand-active-text\)/)
    // Hover only styles tabs that are not selected, so a hovered selected tab keeps the Active_Block.
    const hover = css.match(/@media \(hover: hover\) \{[^@]*?\}\s*\}/)?.[0] ?? ""
    expect(hover).toContain(":hover:not(:disabled):not(:has([data-selected]))")
    expect(css).not.toMatch(/\[data-selected\][^{]*:hover[^{]*\{[^}]*background-color:\s*var\(--brand-hover-bg\)/)
  })

  test("unselected tab is unfilled and muted (9.2)", () => {
    const body = bodies(`${wrapper} {`.slice(0, -2))
    expect(body).toMatch(/background-color:\s*transparent/)
    expect(body).toMatch(/color:\s*var\(--brand-text-muted\)/)
  })

  test("every variant is square with no shadow (9.4)", () => {
    const body = bodies(`${wrapper} {`.slice(0, -2))
    expect(body).toMatch(/border-radius:\s*var\(--brand-radius\)/)
    expect(body).toMatch(/box-shadow:\s*none/)
    const radii = [...css.matchAll(/border-radius:\s*([^;]+);/g)].map((m) => m[1]!.trim())
    expect(radii.length).toBeGreaterThan(0)
    expect(radii.every((r) => r === "var(--brand-radius)" || r === "0")).toBe(true)
  })

  test("settings list is separated by an inline-end hairline, so it mirrors in RTL (9.5, 9.7)", () => {
    const body = bodies(`[data-variant="settings"][data-orientation="vertical"] > [data-slot="tabs-v2-list"] {`.slice(0, -2))
    expect(body).toMatch(/border-inline-end:\s*var\(--brand-border-width\) solid var\(--brand-border-color\)/)
    expect(css).not.toMatch(/border-(left|right)\s*:/)
  })

  test("focus ring and disabled tokens are used (9.6, 9.8)", () => {
    expect(css).toMatch(/outline:\s*var\(--brand-focus-ring\)/)
    expect(css).toMatch(/opacity:\s*var\(--brand-disabled-opacity\)/)
    expect(css).toMatch(/pointer-events:\s*none/)
  })
})

type Mod = typeof import("./tabs")
let mod: Mod
let render: typeof import("solid-js/web").render
let createComponent: typeof import("solid-js").createComponent
let dispose: (() => void) | undefined

beforeAll(async () => {
  if (sharedRegistry) return
  render = (await import("solid-js/web")).render
  createComponent = (await import("solid-js")).createComponent
  mod = await importCompiled<Mod>(join(import.meta.dir, "tabs.tsx"))
})

afterEach(() => {
  if (sharedRegistry) return
  dispose?.()
  dispose = undefined
  document.body.innerHTML = ""
})

// `bun test src` shares one module registry; see `sharedRegistry`.
test.if(sharedRegistry)("runs tabs.dom.test.ts in an isolated process", () => {
  const run = runIsolated(import.meta.path)
  if (run.exitCode !== 0) console.error(run.output)
  expect(run.exitCode).toBe(0)
}, 60_000)

const h = (type: any, props: Record<string, unknown>, children?: () => unknown) =>
  createComponent(type, children ? Object.defineProperty(props, "children", { get: children, enumerable: true }) : props)

/** Mounts four tabs (b disabled by default) and returns the tab buttons keyed by value. */
const mount = (opts: { variant?: any; orientation?: "horizontal" | "vertical"; rtl?: boolean; disabled?: string } = {}) => {
  const host = document.createElement("div")
  document.body.append(host)
  const values = ["a", "b", "c", "d"]
  dispose = render(
    () =>
      h(mod.Tabs, { variant: opts.variant ?? "pill", orientation: opts.orientation, defaultValue: "a" }, () =>
        h(
          mod.Tabs.List,
          { ref: (el: HTMLElement) => opts.rtl && (el.style.direction = "rtl") },
          () => values.map((value) => h(mod.Tabs.Trigger, { value, disabled: value === opts.disabled }, () => value)),
        ),
      ),
    host,
  )
  return Object.fromEntries(values.map((v) => [v, host.querySelector<HTMLElement>(`[role="tab"][data-value="${v}"]`)!]))
}
const press = (el: HTMLElement, key: string) => {
  const event = new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true })
  el.dispatchEvent(event)
  return event
}

describe.skipIf(sharedRegistry)("tabs keyboard behaviour", () => {
  test("renders the v2 slots for the pill variant", () => {
    const t = mount()
    expect(t.a!.getAttribute("data-slot")).toBe("tabs-v2-trigger")
    expect(document.querySelector('[data-component="tabs-v2"]')!.getAttribute("data-variant")).toBe("pill")
    expect(t.a!.hasAttribute("data-selected")).toBe(true)
  })

  test("ArrowRight moves focus to the next tab and wraps at the end (9.6)", async () => {
    const t = mount()
    t.a!.focus()
    press(t.a!, "ArrowRight")
    expect(document.activeElement).toBe(t.b!)
    t.d!.focus()
    press(t.d!, "ArrowRight")
    expect(document.activeElement).toBe(t.a!)
  })

  test("ArrowLeft moves back and wraps at the start (9.6)", () => {
    const t = mount()
    t.a!.focus()
    press(t.a!, "ArrowLeft")
    expect(document.activeElement).toBe(t.d!)
    press(t.d!, "ArrowLeft")
    expect(document.activeElement).toBe(t.c!)
  })

  test("skips disabled tabs", () => {
    const t = mount({ disabled: "b" })
    t.a!.focus()
    press(t.a!, "ArrowRight")
    expect(document.activeElement).toBe(t.c!)
  })

  test("RTL swaps Left and Right (9.7)", () => {
    const t = mount({ rtl: true })
    t.a!.focus()
    press(t.a!, "ArrowLeft")
    expect(document.activeElement).toBe(t.b!)
    press(t.b!, "ArrowRight")
    expect(document.activeElement).toBe(t.a!)
  })

  test("vertical settings variant uses Up/Down and ignores Left/Right (9.6)", () => {
    const t = mount({ variant: "settings", orientation: "vertical" })
    t.a!.focus()
    press(t.a!, "ArrowRight")
    expect(document.activeElement).toBe(t.a!)
    press(t.a!, "ArrowDown")
    expect(document.activeElement).toBe(t.b!)
    press(t.b!, "ArrowUp")
    press(t.a!, "ArrowUp")
    expect(document.activeElement).toBe(t.d!)
  })

  test("selected tab keeps data-selected while hovered and focus moves (9.1)", async () => {
    const t = mount()
    t.a!.dispatchEvent(new MouseEvent("mouseover", { bubbles: true }))
    t.a!.focus()
    press(t.a!, "ArrowRight")
    await settle(0)
    expect(t.a!.hasAttribute("data-selected")).toBe(true)
  })
})
