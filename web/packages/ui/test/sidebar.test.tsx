import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library"
import { afterEach, beforeEach, describe, expect, it } from "vitest"
import { Sidebar, SidebarGroup, SidebarItem, SidebarProvider, SidebarTrigger } from "../src/components/sidebar"
import { readCollapsed, SIDEBAR_STORAGE_KEY, toggleCollapsed, writeCollapsed } from "../src/components/sidebar-state"

beforeEach(() => localStorage.clear())
afterEach(() => {
  cleanup()
  delete (globalThis as { matchMedia?: unknown }).matchMedia
})

function mockMobile(matches: boolean) {
  ;(globalThis as { matchMedia?: unknown }).matchMedia = () => ({
    matches,
    addEventListener() {},
    removeEventListener() {},
  })
}

const app = () => (
  <SidebarProvider>
    <SidebarTrigger />
    <Sidebar aria-label="Main">
      <SidebarGroup label="Nav">
        <SidebarItem href="/" label="Home" active />
        <SidebarItem href="/new" label="New session" />
      </SidebarGroup>
    </Sidebar>
  </SidebarProvider>
)

describe("sidebar-state", () => {
  it("toggles twice back to the start", () => {
    expect(toggleCollapsed(toggleCollapsed(false))).toBe(false)
    expect(toggleCollapsed(true)).toBe(false)
  })
  it("round-trips through storage and defaults to false", () => {
    expect(readCollapsed()).toBe(false)
    writeCollapsed(true)
    expect(localStorage.getItem(SIDEBAR_STORAGE_KEY)).toBe("1")
    expect(readCollapsed()).toBe(true)
    writeCollapsed(false)
    expect(readCollapsed()).toBe(false)
  })
})

describe("Sidebar", () => {
  it("is w-60 expanded with aria-current on the active item", () => {
    render(app)
    const aside = screen.getByRole("complementary")
    expect(aside.className).toContain("w-60")
    expect(aside.className).toContain("transition-[width]")
    expect(aside.className).toContain("duration-200")
    expect(screen.getByRole("link", { name: "Home" }).getAttribute("aria-current")).toBe("page")
    expect(screen.getByRole("link", { name: "New session" }).getAttribute("aria-current")).toBeNull()
  })

  it("collapses to w-14 with icon-only labelled links and persists", () => {
    render(app)
    fireEvent.click(screen.getByRole("button", { name: "Toggle sidebar" }))
    expect(screen.getByRole("complementary").className).toContain("w-14")
    expect(screen.getByRole("link", { name: "Home" }).textContent).toBe("")
    expect(readCollapsed()).toBe(true)
  })

  it("starts collapsed from storage", () => {
    writeCollapsed(true)
    render(app)
    expect(screen.getByRole("complementary").className).toContain("w-14")
  })

  it("is a left drawer under 768px that opens from the trigger", async () => {
    mockMobile(true)
    render(app)
    expect(screen.queryByRole("complementary")).toBeNull()
    fireEvent.click(screen.getByRole("button", { name: "Toggle sidebar" }))
    const dialog = await screen.findByRole("dialog")
    expect(dialog.className).toContain("left-0")
    expect(dialog.className).toContain("slide-in-from-left")
    expect(dialog.className).toContain("duration-[240ms]")
    await waitFor(() => expect(screen.getByRole("link", { name: "Home" })).toBeTruthy())
  })
})
