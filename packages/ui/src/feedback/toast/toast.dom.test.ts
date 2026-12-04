/**
 * DOM behaviour of the toast (Requirement 5.5, 5.9, 5.10), run against the real solid-sonner under happy-dom.
 */
import { afterEach, beforeAll, describe, expect, jest, test } from "bun:test"
import { readFileSync } from "node:fs"
import { join } from "node:path"
import { runIsolated, settle, sharedRegistry } from "../../test-support/overlay-dom"

type ToastModule = typeof import("./toast")
type Dispose = () => void

let mod: ToastModule
let render: typeof import("solid-js/web").render
let createComponent: typeof import("solid-js").createComponent
let dispose: Dispose | undefined

beforeAll(async () => {
  if (sharedRegistry) return
  render = (await import("solid-js/web")).render
  createComponent = (await import("solid-js")).createComponent
  mod = await import("./toast")
})

afterEach(() => {
  if (sharedRegistry) return
  jest.useRealTimers()
  dispose?.()
  dispose = undefined
  document.body.innerHTML = ""
})

// `bun test src` shares one module registry, so an earlier file may have loaded solid-js's server build already.
// In that case this file's tests run in a fresh process instead; see `sharedRegistry`.
test.if(sharedRegistry)("runs toast.dom.test.ts in an isolated process", () => {
  const run = runIsolated(import.meta.path)
  if (run.exitCode !== 0) console.error(run.output)
  expect(run.exitCode).toBe(0)
}, 60_000)

const mount = () => {
  dispose = render(() => createComponent(mod.Toast.Region, {}), document.body)
}

/** Lets solid-sonner's effects and requestAnimationFrame callbacks run under fake timers. */
const tick = (ms = 0) => jest.advanceTimersByTime(ms)
const find = (id: number) => document.querySelector<HTMLElement>(`[data-testid="toast-v2-${id}"]`)
const list = () => document.querySelector<HTMLElement>("ol[data-sonner-toaster]")!
/** A toast is gone once sonner removes its element, which follows `data-removed` by its exit time. */
const closed = (id: number) => {
  const el = find(id)
  return !el || el.dataset.removed === "true"
}

describe.skipIf(sharedRegistry)("toast duration and pause", () => {
  test("auto-dismisses after the 5000ms default, not before", () => {
    jest.useFakeTimers()
    mount()
    const id = mod.showToast({ title: "Saved" })
    tick(10)
    expect(find(id)).not.toBeNull()
    tick(4900)
    expect(closed(id)).toBe(false)
    tick(200)
    expect(closed(id)).toBe(true)
  })

  test("honours a configured duration", () => {
    jest.useFakeTimers()
    mount()
    const id = mod.showToast({ title: "Quick", duration: 1000 })
    tick(900)
    expect(closed(id)).toBe(false)
    tick(200)
    expect(closed(id)).toBe(true)
  })

  test("a persistent toast does not auto-dismiss", () => {
    jest.useFakeTimers()
    mount()
    const id = mod.showToast({ title: "Stay", persistent: true })
    tick(60_000)
    expect(closed(id)).toBe(false)
  })

  test("pointer over the toast region pauses the countdown, leaving resumes with the remaining time", () => {
    jest.useFakeTimers()
    mount()
    const id = mod.showToast({ title: "Hover me", duration: 3000 })
    tick(2000)
    list().dispatchEvent(new MouseEvent("mouseenter", { bubbles: false }))
    tick(10_000)
    expect(closed(id)).toBe(false)
    list().dispatchEvent(new MouseEvent("mouseleave", { bubbles: false }))
    tick(900)
    expect(closed(id)).toBe(false)
    // Sonner schedules the removal in an effect that the first tick lets run.
    tick(0)
    tick(300)
    expect(closed(id)).toBe(true)
  })

  test("keyboard focus inside the toast pauses the countdown and blur resumes it (Requirement 5.9)", () => {
    jest.useFakeTimers()
    mount()
    const id = mod.showToast({ title: "Focus me", duration: 1000, actions: [{ label: "Undo", onClick: () => {} }] })
    tick(10)
    const button = find(id)!.querySelector<HTMLButtonElement>("button[data-component='button-v2']")!
    button.focus()
    button.dispatchEvent(new FocusEvent("focusin", { bubbles: true }))
    tick(5000)
    expect(closed(id)).toBe(false)
    button.dispatchEvent(new FocusEvent("focusout", { bubbles: true, relatedTarget: document.body }))
    tick(1300)
    tick(0)
    tick(300)
    expect(closed(id)).toBe(true)
  })
})

describe.skipIf(sharedRegistry)("toast action", () => {
  // These use real timers: toaster.dismiss reaches the DOM through requestAnimationFrame, which fake timers do not drive.
  const action = (id: number) => find(id)!.querySelector<HTMLButtonElement>("button[data-component='button-v2']")!

  test("runs the action once and dismisses the toast, even on repeated activation", async () => {
    mount()
    let runs = 0
    const id = mod.showToast({ title: "Deleted", actions: [{ label: "Undo", onClick: () => void runs++ }] })
    await settle(20)
    expect(action(id).textContent).toBe("Undo")
    action(id).click()
    action(id).click()
    expect(runs).toBe(1)
    await settle(50)
    expect(closed(id)).toBe(true)
  })

  test("the 'dismiss' action closes the toast", async () => {
    mount()
    const id = mod.showToast({ title: "Heads up", actions: [{ label: "OK", onClick: "dismiss" }] })
    await settle(20)
    action(id).click()
    await settle(50)
    expect(closed(id)).toBe(true)
  })

  test("a secondary action renders as the ghost secondary button and is a native, keyboard-reachable button", () => {
    jest.useFakeTimers()
    mount()
    const id = mod.showToast({ title: "Pick", actions: [{ label: "Later", variant: "secondary", onClick: () => {} }] })
    tick(10)
    const button = find(id)!.querySelector<HTMLButtonElement>("button[data-component='button-v2']")!
    expect(button.tagName).toBe("BUTTON")
    expect(button.dataset.variant).toBe("ghost")
    expect(button.getAttribute("tabindex")).not.toBe("-1")
  })
})

describe.skipIf(sharedRegistry)("toast status accent", () => {
  const classes = (id: number) => [...find(id)!.classList]

  test.each(["default", "success", "error", "loading"] as const)("variant %s sets its toast-v2-- class", (variant) => {
    jest.useFakeTimers()
    mount()
    const id = mod.showToast({ title: variant, variant })
    tick(10)
    expect(classes(id)).toContain("toast-v2")
    expect(classes(id)).toContain(`toast-v2--${variant}`)
  })

  test.each(["warning", "info"] as const)("variant %s sets its toast-v2-- class and a status icon", (variant) => {
    jest.useFakeTimers()
    mount()
    const id = mod.showToast({ title: variant, variant })
    tick(10)
    expect(classes(id)).toContain(`toast-v2--${variant}`)
    expect(find(id)!.querySelector("[data-icon] svg")).not.toBeNull()
  })

  const css = readFileSync(join(import.meta.dir, "toast.css"), "utf8")
  test("toast has a 4px inline-start accent border, 0 radius, no shadow", () => {
    expect(css).toMatch(/border-inline-start:\s*4px solid var\(--toast-accent\)/)
    expect(css).toMatch(/border-radius:\s*var\(--brand-radius\)/)
    expect(css).toMatch(/\n\s*box-shadow:\s*none;/)
  })

  const tokens = { success: "success", error: "danger", warning: "warning", info: "info" } as const
  test.each(["success", "error", "warning", "info"] as const)(
    "toast-v2--%s sets --toast-accent from its theme token (Requirement 5.5)",
    (status) => {
      const rule = new RegExp(`toast-v2--${status}\\s*\\{[^}]*--toast-accent:\\s*var\\(--v2-state-fg-${tokens[status]}\\)`)
      expect(rule.test(css)).toBe(true)
    },
  )
})
