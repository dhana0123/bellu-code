/**
 * DOM behaviour of switch, checkbox and radio (Requirements 8.12, 8.13): activation changes state at once, and a
 * disabled control ignores activation and keeps its value. Runs the real Kobalte controls under happy-dom.
 */
import { afterEach, beforeAll, describe, expect, test } from "bun:test"
import { runIsolated, settle, sharedRegistry } from "../test-support/overlay-dom"
let render: typeof import("solid-js/web").render
let createComponent: typeof import("solid-js").createComponent
let Switch: typeof import("./switch/switch").Switch
let Checkbox: typeof import("./checkbox/checkbox").Checkbox
let dispose: (() => void) | undefined
beforeAll(async () => {
  if (sharedRegistry) return
  render = (await import("solid-js/web")).render
  createComponent = (await import("solid-js")).createComponent
  Switch = (await import("./switch/switch")).Switch
  Checkbox = (await import("./checkbox/checkbox")).Checkbox
})
afterEach(() => {
  if (sharedRegistry) return
  dispose?.()
  dispose = undefined
  document.body.innerHTML = ""
})
// `bun test src` shares one module registry, so an earlier file may have loaded solid-js's server build already.
test.if(sharedRegistry)("runs toggles.dom.test.ts in an isolated process", () => {
  const run = runIsolated(import.meta.path)
  if (run.exitCode !== 0) console.error(run.output)
  expect(run.exitCode).toBe(0)
}, 60_000)
const mount = (component: unknown, props: Record<string, unknown>) => {
  const host = document.createElement("div")
  document.body.append(host)
  dispose = render(() => createComponent(component as never, { children: "Label", ...props } as never), host)
  return host
}
const cases = () =>
  [
    ["switch", Switch, `[data-component="switch"]`],
    ["checkbox", Checkbox, `[data-component="checkbox"]`],
  ] as const
describe.skipIf(sharedRegistry)("toggle activation", () => {
  for (const [name, idx] of [["switch", 0], ["checkbox", 1]] as const) {
    test(`${name} changes state on click within 150ms`, async () => {
      const [, component, root] = cases()[idx]!
      const host = mount(component, {})
      const el = host.querySelector(root)!
      const input = host.querySelector("input")!
      expect(el.hasAttribute("data-checked")).toBe(false)
      const start = performance.now()
      input.click()
      await settle(0)
      expect(performance.now() - start).toBeLessThan(150)
      expect(el.hasAttribute("data-checked")).toBe(true)
      expect(input.checked).toBe(true)
    })
    test(`${name} ignores activation and keeps its value when disabled`, async () => {
      const [, component, root] = cases()[idx]!
      const calls: boolean[] = []
      const host = mount(component, { disabled: true, onChange: (v: boolean) => calls.push(v) })
      const el = host.querySelector(root)!
      const input = host.querySelector("input")!
      expect(el.hasAttribute("data-disabled")).toBe(true)
      input.click()
      await settle(0)
      expect(calls).toEqual([])
      expect(el.hasAttribute("data-checked")).toBe(false)
    })
    test(`${name} keeps a checked value when disabled`, async () => {
      const [, component, root] = cases()[idx]!
      const host = mount(component, { disabled: true, checked: true })
      host.querySelector("input")!.click()
      await settle(0)
      expect(host.querySelector(root)!.hasAttribute("data-checked")).toBe(true)
    })
  }
})
