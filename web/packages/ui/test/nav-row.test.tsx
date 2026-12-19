import { cleanup, fireEvent, render } from "@solidjs/testing-library"
import { afterEach, describe, expect, it, vi } from "vitest"
import { Kbd } from "../src/components/kbd"
import { NavRow } from "../src/components/nav-row"
import { ProjectTile } from "../src/components/project-tile"
afterEach(cleanup)
const icon = () => <svg />
describe("NavRow", () => {
  it("renders a link with aria-current and data-nav when current", () => {
    const { container } = render(() => <NavRow href="/x" label="X" icon={icon()} current />)
    const a = container.querySelector("a")!
    expect(a.getAttribute("aria-current")).toBe("page")
    expect(a.getAttribute("data-nav")).toBe("/x")
    expect(a.className).toContain("bg-selected")
    expect(a.className).toContain("h-7")
  })
  it("renders a button with aria-pressed and fires onClick", () => {
    const onClick = vi.fn()
    const { container } = render(() => <NavRow label="Home" icon={icon()} pressed onClick={onClick} />)
    const b = container.querySelector("button")!
    expect(b.getAttribute("aria-pressed")).toBe("true")
    fireEvent.click(b)
    expect(onClick).toHaveBeenCalledOnce()
  })
  it("shows shortcut hidden from AT, exposes aria-keyshortcuts, indents children", () => {
    const { container } = render(() => <NavRow href="/y" label="Y" icon={icon()} shortcut={["⌘", "B"]} indent />)
    const a = container.querySelector("a")!
    expect(a.getAttribute("aria-keyshortcuts")).toBe("⌘+B")
    expect(a.className).toContain("ps-8")
    expect(a.querySelector("[data-kbd]")!.getAttribute("aria-hidden")).toBe("true")
    expect(a.getAttribute("aria-current")).toBeNull()
  })
})
describe("Kbd and ProjectTile", () => {
  it("Kbd renders each key", () => {
    const { container } = render(() => <Kbd keys={["⌘", "⇧", "F"]} />)
    expect(container.querySelectorAll("[data-kbd] > span").length).toBe(3)
  })
  it("ProjectTile uses hue token classes, size, and is aria-hidden", () => {
    const { container } = render(() => <ProjectTile hue="blue" label="p" size={20} />)
    const t = container.firstElementChild!
    expect(t.getAttribute("aria-hidden")).toBe("true")
    expect(t.className).toContain("bg-tile-blue")
    expect(t.className).toContain("ring-tile-blue-edge")
    expect(t.className).toContain("size-5")
    expect(t.querySelectorAll("svg polygon").length).toBe(3)
  })
})
