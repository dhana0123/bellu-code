/**
 * DOM behaviour of the loading and error states (Requirements 15.2, 15.3, 15.6): retry re-issues the request once per
 * activation and shows loading, the 30s timeout shows the timeout label, user input stays in the view.
 */
import { afterEach, beforeAll, describe, expect, jest, test } from "bun:test"
import { readFileSync } from "node:fs"
import { join } from "node:path"
import { runIsolated, sharedRegistry } from "../../test-support/overlay-dom"

type View = typeof import("./state-view")
type Driver = typeof import("./driver")
let view: View
let driver: Driver
let render: typeof import("solid-js/web").render
let createComponent: typeof import("solid-js").createComponent
let dispose: (() => void) | undefined

beforeAll(async () => {
  if (sharedRegistry) return
  render = (await import("solid-js/web")).render
  const solid = await import("solid-js")
  createComponent = solid.createComponent
  view = await import("./state-view")
  driver = await import("./driver")
})

afterEach(() => {
  jest.useRealTimers()
  if (sharedRegistry) return
  dispose?.()
  dispose = undefined
  document.body.innerHTML = ""
})

// `bun test src` shares one module registry; see `sharedRegistry`. Rerun this file in a fresh process then.
test.if(sharedRegistry)("runs state-view.dom.test.ts in an isolated process", () => {
  const run = runIsolated(import.meta.path)
  if (run.exitCode !== 0) console.error(run.output)
  expect(run.exitCode).toBe(0)
}, 60_000)

/** A view with a draft input next to the failed content, driven by the real load machine. */
const mount = () => {
  const requests = { count: 0 }
  let send!: ReturnType<Driver["createLoadMachine"]>["send"]
  const host = document.createElement("div")
  document.body.append(host)
  dispose = render(
    () =>
      createComponent(() => {
        const load = driver.createLoadMachine(() => void requests.count++)
        send = load.send
        const status = () => load.state().status
        return [
          document.createElement("input"),
          () =>
            status() === "loading" ? createComponent(view.LoadingState, { label: "Loading" }) : undefined,
          () =>
            status() === "error" || status() === "timeout"
              ? createComponent(view.ErrorState, {
                  label: status() === "timeout" ? "Timed out" : "Error",
                  retryLabel: "Retry",
                  onRetry: () => load.send({ type: "retry" }),
                })
              : undefined,
        ] as unknown as import("solid-js").JSX.Element
      }, {}),
    host,
  )
  const input = host.querySelector("input")!
  return { host, requests, send: (e: Parameters<typeof send>[0]) => send(e), input }
}
const state = () => document.querySelector("[data-component='state-view']")?.getAttribute("data-state")
const retry = () => [...document.querySelectorAll("button")].find((b) => b.textContent?.includes("Retry"))!
const label = () => document.querySelector("[data-slot='state-view-label']")?.textContent

describe.skipIf(sharedRegistry)("loading and error states", () => {
  test("error renders a text label, role alert and a retry button", () => {
    const m = mount()
    m.send({ type: "load" })
    m.send({ type: "failed" })
    expect(state()).toBe("error")
    expect(document.querySelector("[role='alert']")).not.toBeNull()
    expect(label()).toBe("Error")
    expect(retry()).toBeDefined()
  })

  test("retry shows loading and re-issues the request once per activation", () => {
    const m = mount()
    m.send({ type: "load" })
    expect(m.requests.count).toBe(1)
    m.send({ type: "failed" })
    retry().click()
    expect(state()).toBe("loading")
    expect(label()).toBe("Loading")
    expect(m.requests.count).toBe(2)
    // Further retry events while loading are ignored.
    m.send({ type: "retry" })
    expect(m.requests.count).toBe(2)
    m.send({ type: "failed" })
    retry().click()
    expect(m.requests.count).toBe(3)
  })

  test("keeps user input while in error and loading states", () => {
    const m = mount()
    m.input.value = "draft message"
    m.send({ type: "load" })
    m.send({ type: "failed" })
    retry().click()
    expect(m.input.isConnected).toBe(true)
    expect(m.input.value).toBe("draft message")
  })

  test("shows the timeout label after 30s without a result", () => {
    jest.useFakeTimers()
    const m = mount()
    m.send({ type: "load" })
    jest.advanceTimersByTime(29_999)
    expect(state()).toBe("loading")
    jest.advanceTimersByTime(1)
    expect(state()).toBe("error")
    expect(label()).toBe("Timed out")
    expect(retry()).toBeDefined()
    // A late success after the timeout is ignored.
    m.send({ type: "succeeded" })
    expect(state()).toBe("error")
  })

  test("retry after a timeout loads again and arms a fresh 30s timer", () => {
    jest.useFakeTimers()
    const m = mount()
    m.send({ type: "load" })
    jest.advanceTimersByTime(30_000)
    retry().click()
    expect(state()).toBe("loading")
    expect(m.requests.count).toBe(2)
    jest.advanceTimersByTime(29_000)
    expect(state()).toBe("loading")
    jest.advanceTimersByTime(1_000)
    expect(label()).toBe("Timed out")
  })

  test("a result before 30s cancels the timeout", () => {
    jest.useFakeTimers()
    const m = mount()
    m.send({ type: "load" })
    m.send({ type: "succeeded" })
    jest.advanceTimersByTime(60_000)
    expect(document.querySelector("[data-component='state-view']")).toBeNull()
  })
})

describe.skipIf(sharedRegistry)("loading indicator", () => {
  test("renders a labelled status with a decorative indicator", () => {
    const host = document.createElement("div")
    document.body.append(host)
    dispose = render(() => createComponent(view.LoadingState, { label: "Loading" }), host)
    expect(host.querySelector("[role='status']")).not.toBeNull()
    expect(label()).toBe("Loading")
    expect(host.querySelector("[data-slot='state-view-indicator']")!.getAttribute("aria-hidden")).toBe("true")
  })

  test("reduced motion swaps the sweep for a static full bar (stylesheet rule)", () => {
    // happy-dom does not evaluate the cascade, so assert the rule itself.
    const css = readFileSync(join(import.meta.dir, "state-view.css"), "utf8")
    const rule = css.match(/:root\[data-motion="reduce"\][^{]*indicator[^{]*::after\s*\{([^}]*)\}/)
    expect(rule).not.toBeNull()
    expect(rule![1]).toContain("animation: none")
    expect(rule![1]).toContain("width: 100%")
  })

  test("indicator has square ends", () => {
    const css = readFileSync(join(import.meta.dir, "state-view.css"), "utf8")
    expect(css).not.toMatch(/state-view-indicator[^}]*border-radius:\s*[1-9]/)
  })
})

describe.skipIf(sharedRegistry)("empty state", () => {
  const mountEmpty = (title: string, description?: string) => {
    const host = document.createElement("div")
    document.body.append(host)
    dispose = render(() => createComponent(view.EmptyState, { icon: "folder" as never, title, description }), host)
    return host
  }
  test("truncates title to 80 and help text to 200 characters", () => {
    const host = mountEmpty("t".repeat(120), "d".repeat(300))
    expect(host.querySelector("[data-slot='state-view-title']")!.textContent).toHaveLength(80)
    expect(host.querySelector("[data-slot='state-view-help']")!.textContent).toHaveLength(200)
  })
  test("keeps short text intact and omits empty help text", () => {
    const host = mountEmpty("No sessions")
    expect(host.querySelector("[data-slot='state-view-title']")!.textContent).toBe("No sessions")
    expect(host.querySelector("[data-slot='state-view-help']")).toBeNull()
    expect(host.querySelectorAll("svg")).toHaveLength(1)
  })
  // Icon sets its own data-slot="icon-svg", so EmptyState wraps it in an element carrying data-slot="state-view-icon"
  // for the colour rule in state-view.css to match.
  test("icon is wrapped in a state-view-icon element so the colour rule matches", () => {
    const host = mountEmpty("No sessions")
    const wrapper = host.querySelector("[data-slot='state-view-icon']")
    expect(wrapper).not.toBeNull()
    expect(wrapper!.querySelector("svg")!.getAttribute("data-slot")).toBe("icon-svg")
  })
})
