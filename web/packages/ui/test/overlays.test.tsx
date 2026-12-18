import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library"
import { afterEach, describe, expect, it } from "vitest"
import { Dialog, DialogContent, DialogDescription, DialogTitle, DialogTrigger } from "../src/components/dialog"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "../src/components/dropdown-menu"
import { TabsContent, TabsList, TabsRoot, TabsTrigger } from "../src/components/tabs"
import { Tooltip, TooltipContent, TooltipTrigger } from "../src/components/tooltip"

afterEach(cleanup)

/** jsdom has no CSS animations, so the exit presence waits for animationend; fire it. */
async function expectClosed(role: string) {
  const el = screen.queryByRole(role)
  if (el) {
    expect(el.hasAttribute("data-closed")).toBe(true)
    const end = new Event("animationend", { bubbles: true })
    Object.defineProperty(end, "animationName", { value: getComputedStyle(el).animationName ?? "" })
    el.dispatchEvent(end)
  }
  await waitFor(() => expect(screen.queryByRole(role)).toBeNull())
}

describe("Tabs", () => {
  it("exposes tab roles and moves selection with arrow keys", async () => {
    render(() => (
      <TabsRoot defaultValue="a" class="x-root">
        <TabsList aria-label="t">
          <TabsTrigger value="a">A</TabsTrigger>
          <TabsTrigger value="b">B</TabsTrigger>
        </TabsList>
        <TabsContent value="a">panel-a</TabsContent>
        <TabsContent value="b">panel-b</TabsContent>
      </TabsRoot>
    ))
    expect(screen.getByRole("tablist")).toBeTruthy()
    const a = screen.getByRole("tab", { name: "A" })
    expect(a.getAttribute("aria-selected")).toBe("true")
    expect(screen.getByText("panel-a")).toBeTruthy()
    a.focus()
    fireEvent.keyDown(a, { key: "ArrowRight" })
    await waitFor(() => expect(screen.getByRole("tab", { name: "B" }).getAttribute("aria-selected")).toBe("true"))
    expect(screen.getByRole("tabpanel", { name: "B" }).textContent).toBe("panel-b")
  })
})

describe("Dialog", () => {
  it("opens with role dialog, closes on Escape and returns focus to the trigger", async () => {
    render(() => (
      <Dialog>
        <DialogTrigger>open</DialogTrigger>
        <DialogContent class="x-content">
          <DialogTitle>Title</DialogTitle>
          <DialogDescription>Desc</DialogDescription>
        </DialogContent>
      </Dialog>
    ))
    const trigger = screen.getByRole("button", { name: "open" })
    trigger.focus()
    fireEvent.click(trigger)
    const dlg = await screen.findByRole("dialog")
    expect(dlg.className).toContain("x-content")
    expect(dlg.className).toContain("data-[expanded]:zoom-in-[0.97]")
    fireEvent.keyDown(dlg, { key: "Escape" })
    await expectClosed("dialog")
    await waitFor(() => expect(document.activeElement).toBe(trigger))
  })
})

describe("DropdownMenu", () => {
  it("opens with ArrowDown, exposes menu and menuitem roles, closes on Escape and refocuses the trigger", async () => {
    let picked = 0
    render(() => (
      <DropdownMenu>
        <DropdownMenuTrigger>menu</DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuItem onSelect={() => picked++}>One</DropdownMenuItem>
          <DropdownMenuItem>Two</DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    ))
    const trigger = screen.getByRole("button", { name: "menu" })
    trigger.focus()
    fireEvent.keyDown(trigger, { key: "ArrowDown" })
    const menu = await screen.findByRole("menu")
    expect(menu).toBeTruthy()
    expect(screen.getAllByRole("menuitem")).toHaveLength(2)
    fireEvent.keyDown(menu, { key: "Escape" })
    await expectClosed("menu")
    await waitFor(() => expect(document.activeElement).toBe(trigger))
    expect(picked).toBe(0)
  })
})

describe("Tooltip", () => {
  it("shows role tooltip on focus and hides on Escape", async () => {
    render(() => (
      <Tooltip openDelay={0}>
        <TooltipTrigger>hover</TooltipTrigger>
        <TooltipContent>Hint</TooltipContent>
      </Tooltip>
    ))
    const trigger = screen.getByRole("button", { name: "hover" })
    fireEvent.focus(trigger)
    fireEvent.keyDown(trigger, { key: "Enter" })
    fireEvent.pointerMove(trigger, { pointerType: "mouse" })
    const tip = await screen.findByRole("tooltip")
    expect(tip.textContent).toBe("Hint")
    fireEvent.keyDown(trigger, { key: "Escape" })
    await expectClosed("tooltip")
  })
})
