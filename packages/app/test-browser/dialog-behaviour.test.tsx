// Brand UI consistency, Requirements 3.6, 3.7 and 3.10: the brand restyle of the dialog keeps its focus and stacking
// behaviour. These tests drive the real `useDialog()` stack and `Dialog` component (with Kobalte) in happy-dom.
import { afterEach, expect, test } from "bun:test"
import { createComponent, type JSX } from "solid-js"
import { render } from "solid-js/web"
import { compileWithSolidDom } from "./fixtures/solid-dom-compile"

const contextFile = Bun.resolveSync("@bellucode/ui/context/dialog", import.meta.dir)
const dialogFile = Bun.resolveSync("@bellucode/ui/dialog", import.meta.dir)
const compiled = compileWithSolidDom([contextFile, dialogFile])
const { DialogProvider, useDialog } = (await import(
  compiled(contextFile)
)) as typeof import("@bellucode/ui/context/dialog")
const { Dialog } = (await import(compiled(dialogFile))) as typeof import("@bellucode/ui/dialog")

// Longer than the 100ms exit animation the stack waits for before it unmounts a closed dialog.
const EXIT_MS = 400
const wait = (ms = 30) => new Promise((resolve) => setTimeout(resolve, ms))
const disposers: Array<() => void> = []

afterEach(() => {
  disposers.splice(0).forEach((dispose) => dispose())
  document.body.innerHTML = ""
})

function mount() {
  const host = document.createElement("div")
  const opener = document.createElement("button")
  opener.textContent = "opener"
  document.body.append(host, opener)
  let api!: ReturnType<typeof useDialog>

  function Capture() {
    api = useDialog()
    return null
  }

  disposers.push(
    render(
      // This file's JSX compiles to Solid's hyperscript, which evaluates children before the provider sets its
      // context. A function child is resolved later, inside the provider.
      () =>
        createComponent(DialogProvider, {
          get children() {
            // Solid resolves function children at render time; JSX.Element does not model that.
            return (() => createComponent(Capture, {})) as unknown as JSX.Element
          },
        }),
      host,
    ),
  )

  return { api: () => api, opener }
}

function panel(id: string) {
  return () => (
    <Dialog>
      <button data-testid={`${id}-button`}>action</button>
      <input data-testid={`${id}-input`} />
    </Dialog>
  )
}

const contents = () => Array.from(document.querySelectorAll<HTMLElement>('[data-slot="dialog-content"]'))
const overlays = () => Array.from(document.querySelectorAll<HTMLElement>('[data-component="dialog-overlay"]'))
const byId = (id: string) => document.querySelector<HTMLElement>(`[data-testid="${id}"]`)
const escape = () =>
  window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true }))

async function push(ctx: ReturnType<typeof mount>, id: string) {
  ctx.api().push(panel(id))
  await wait()
}

test("focus moves to the dialog's first text field on open", async () => {
  const ctx = mount()
  ctx.opener.focus()
  await push(ctx, "a")

  expect(contents()).toHaveLength(1)
  // The dialog skips the button before it, as it skips the close button, and focuses the first text field.
  expect(document.activeElement).toBe(byId("a-input"))
})

test("focus stays inside the dialog while it is open", async () => {
  const ctx = mount()
  ctx.opener.focus()
  await push(ctx, "a")

  ctx.opener.focus()
  await wait()

  expect(contents()[0]?.contains(document.activeElement)).toBe(true)
})

test("Escape closes only the top dialog, and the dialog below is unchanged after the pop", async () => {
  const ctx = mount()
  ctx.opener.focus()
  await push(ctx, "a")
  const first = contents()[0]!
  const before = first.closest('[data-component="dialog-v2"]')!.outerHTML
  await push(ctx, "b")
  expect(contents()).toHaveLength(2)

  escape()
  await wait(EXIT_MS)

  expect(contents()).toEqual([first])
  expect(byId("b-input")).toBeNull()
  expect(first.closest('[data-component="dialog-v2"]')!.outerHTML).toBe(before)
  // Focus returns to where it was in the dialog below when the top one opened.
  expect(document.activeElement).toBe(byId("a-input"))

  escape()
  await wait(EXIT_MS)

  expect(contents()).toHaveLength(0)
  expect(document.activeElement).toBe(ctx.opener)
})

test("focus returns to the opener when the dialog closes", async () => {
  const ctx = mount()
  ctx.opener.focus()
  await push(ctx, "a")
  expect(document.activeElement).not.toBe(ctx.opener)

  escape()
  await wait(EXIT_MS)

  expect(contents()).toHaveLength(0)
  expect(document.activeElement).toBe(ctx.opener)
})

test("stacked dialogs render one overlay per layer, top layer above", async () => {
  const ctx = mount()
  await push(ctx, "a")
  await push(ctx, "b")

  const [lower, upper] = overlays()
  expect(overlays()).toHaveLength(2)
  expect(Number(upper!.style.zIndex)).toBeGreaterThan(Number(lower!.style.zIndex))
})

// Requirement 3.6: Kobalte's Portal wraps each overlay in its own <div>, so siblings cannot tell layers apart. The stack
// marks every overlay above the bottom layer with `data-stacked`, and dialog.css makes those transparent.
test("Requirement 3.6: only the first overlay of a stack paints the scrim", async () => {
  const ctx = mount()
  await push(ctx, "a")
  await push(ctx, "b")

  const [lower, upper] = overlays()
  expect(lower!.hasAttribute("data-stacked")).toBe(false)
  expect(upper!.hasAttribute("data-stacked")).toBe(true)
  const css = await Bun.file(dialogFile.replace(/dialog\.tsx$/, "dialog.css")).text()
  expect(css).toContain('[data-component="dialog-overlay"][data-stacked]')
})
