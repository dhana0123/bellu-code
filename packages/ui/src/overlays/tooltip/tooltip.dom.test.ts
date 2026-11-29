/**
 * DOM behaviour of the tooltip (Requirement 5.7): shows on keyboard focus, hides on blur or Escape.
 * Runs the real Kobalte tooltip under happy-dom.
 */
import { afterEach, beforeAll, describe, expect, test } from "bun:test"
import { readFileSync } from "node:fs"
import { join } from "node:path"
import { importCompiled, runIsolated, settle, sharedRegistry } from "../../test-support/overlay-dom"

type Mod = typeof import("./tooltip")
let mod: Mod
let render: typeof import("solid-js/web").render
let createComponent: typeof import("solid-js").createComponent
let dispose: (() => void) | undefined

beforeAll(async () => {
  if (sharedRegistry) return
  render = (await import("solid-js/web")).render
  createComponent = (await import("solid-js")).createComponent
  // Compiled with Solid's JSX compiler: the hyperscript preload breaks `<Trigger as={adopt}>`.
  mod = await importCompiled<Mod>(join(import.meta.dir, "tooltip.tsx"))
})

afterEach(() => {
  if (sharedRegistry) return
  dispose?.()
  dispose = undefined
  document.body.innerHTML = ""
})

// `bun test src` shares one module registry, so an earlier file may have loaded solid-js's server build already.
// In that case this file's tests run in a fresh process instead; see `sharedRegistry`.
test.if(sharedRegistry)("runs tooltip.dom.test.ts in an isolated process", () => {
  const run = runIsolated(import.meta.path)
  if (run.exitCode !== 0) console.error(run.output)
  expect(run.exitCode).toBe(0)
}, 60_000)

/** Mounts a tooltip around a focusable trigger and returns the trigger element. */
const mount = (value = "Save file") => {
  const host = document.createElement("div")
  document.body.append(host)
  dispose = render(
    () =>
      createComponent(mod.Tooltip, {
        value,
        triggerTabIndex: 0,
        get children() {
          return "Trigger"
        },
      }),
    host,
  )
  return host.querySelector<HTMLElement>("[data-component='tooltip-v2-trigger']")!
}
const content = () => document.querySelector<HTMLElement>("[data-component='tooltip-v2']")
const isOpen = () => {
  const el = content()
  return !!el && !el.hasAttribute("data-closed")
}
/**
 * happy-dom runs no CSS animations, so Kobalte's presence keeps the content mounted waiting for an exit animation
 * that never ends. Fire the `animationend` a browser would, then the content is removed if the tooltip closed.
 */
const finishExit = async () => {
  const el = content()
  if (!el) return
  const end = new Event("animationend")
  Object.defineProperty(end, "animationName", { value: getComputedStyle(el).animationName ?? "" })
  el.dispatchEvent(end)
  await settle(0)
}

describe.skipIf(sharedRegistry)("tooltip keyboard behaviour", () => {
  test("is not rendered before any interaction", () => {
    mount()
    expect(content()).toBeNull()
  })

  test("shows on keyboard focus within 150ms", async () => {
    const trigger = mount()
    trigger.focus()
    await settle(150)
    expect(isOpen()).toBe(true)
    expect(content()!.textContent).toBe("Save file")
  })

  test("hides when the trigger loses focus", async () => {
    const trigger = mount()
    trigger.focus()
    await settle(150)
    expect(isOpen()).toBe(true)
    trigger.blur()
    await settle(150)
    await finishExit()
    expect(content()).toBeNull()
  })

  test("hides on Escape", async () => {
    const trigger = mount()
    trigger.focus()
    await settle(150)
    expect(isOpen()).toBe(true)
    trigger.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }))
    await settle(150)
    await finishExit()
    expect(content()).toBeNull()
  })

  test("the trigger is keyboard reachable", () => {
    expect(mount().tabIndex).toBe(0)
  })
})

describe.skipIf(sharedRegistry)("tooltip brand styling", () => {
  const css = readFileSync(join(import.meta.dir, "tooltip.css"), "utf8")
  const standard = css.slice(css.indexOf('[data-component="tooltip-v2"][data-appearance="standard"]'))

  test("standard appearance uses brand radius, hairline border and no shadow", () => {
    expect(standard).toMatch(/border:\s*var\(--brand-border-width\) solid/)
    expect(standard).toMatch(/border-radius:\s*var\(--brand-radius\)/)
    expect(standard).toMatch(/box-shadow:\s*none/)
  })

  test("compact (default) appearance also has brand radius, 1px border and no shadow (Requirement 5.1)", () => {
    const compact = css.slice(css.indexOf('[data-component="tooltip-v2"] {'), css.indexOf('[data-component="tooltip-v2"][data-appearance="standard"]'))
    expect(compact).toMatch(/border:\s*var\(--brand-border-width\) solid/)
    expect(compact).toMatch(/border-radius:\s*var\(--brand-radius\)/)
    expect(compact).toMatch(/box-shadow:\s*none/)
    expect(compact).not.toMatch(/--radius-sm|--v2-elevation-floating/)
  })
})
