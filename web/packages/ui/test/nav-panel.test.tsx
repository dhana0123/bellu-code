import { cleanup, fireEvent, render, screen } from "@solidjs/testing-library"
import { afterEach, describe, expect, it, vi } from "vitest"
import { CollapsedToggle, NavPanel } from "../src/components/nav-panel"
import { readCollapsed, writeCollapsed } from "../src/components/sidebar-state"

afterEach(cleanup)

describe("NavPanel", () => {
  it("reflects the phase in data-state and makes closed content inert", () => {
    const { container, unmount } = render(() => (
      <NavPanel phase="closed" attempt={1} onLanded={() => {}} label="Main"><a href="/">Home</a></NavPanel>
    ))
    const aside = screen.getByLabelText("Main")
    expect(aside.getAttribute("data-state")).toBe("closed")
    expect(aside.className).toContain("w-0")
    expect(container.querySelector("[data-slot=nav-panel-content]")?.hasAttribute("inert")).toBe(true)
    unmount()
    render(() => (
      <NavPanel phase="open" attempt={1} onLanded={() => {}} label="Main"><a href="/">Home</a></NavPanel>
    ))
    expect(screen.getByLabelText("Main").className).toContain("w-60")
    expect(document.querySelector("[data-slot=nav-panel-content]")?.hasAttribute("inert")).toBe(false)
  })

  it("reports onLanded with the attempt only for width transitions", () => {
    const onLanded = vi.fn()
    render(() => <NavPanel phase="closing" attempt={7} onLanded={onLanded} label="Main">x</NavPanel>)
    const aside = screen.getByLabelText("Main")
    fireEvent(aside, Object.assign(new Event("transitionend", { bubbles: true }), { propertyName: "opacity" }))
    expect(onLanded).not.toHaveBeenCalled()
    fireEvent(aside, Object.assign(new Event("transitionend", { bubbles: true }), { propertyName: "width" }))
    expect(onLanded).toHaveBeenCalledWith(7)
  })
})

describe("CollapsedToggle", () => {
  it("fires toggle and pointer callbacks", () => {
    const [t, e, l] = [vi.fn(), vi.fn(), vi.fn()]
    render(() => <CollapsedToggle onToggle={t} onPointerEnter={e} onPointerLeave={l} />)
    const b = screen.getByRole("button", { name: "Open sidebar" })
    fireEvent.pointerEnter(b)
    fireEvent.pointerLeave(b)
    fireEvent.click(b)
    expect([t, e, l].every((f) => f.mock.calls.length === 1)).toBe(true)
  })
})

describe("collapsed storage", () => {
  it("persists under bellu.nav.collapsed", () => {
    localStorage.clear()
    writeCollapsed(true)
    expect(localStorage.getItem("bellu.nav.collapsed")).toBe("1")
    expect(readCollapsed()).toBe(true)
  })
})
