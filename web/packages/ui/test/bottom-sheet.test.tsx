import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library"
import { afterEach, describe, expect, it } from "vitest"
import {
  BottomSheet,
  BottomSheetContent,
  BottomSheetDescription,
  BottomSheetTitle,
  BottomSheetTrigger,
} from "../src/components/bottom-sheet"
afterEach(cleanup)
const sheet = () => (
  <BottomSheet>
    <BottomSheetTrigger>open</BottomSheetTrigger>
    <BottomSheetContent class="x-sheet">
      <BottomSheetTitle>Menu</BottomSheetTitle>
      <BottomSheetDescription>Navigate</BottomSheetDescription>
      <button>first</button>
      <button>last</button>
    </BottomSheetContent>
  </BottomSheet>
)
describe("BottomSheet", () => {
  it("opens as a dialog with the sized classes and a 32x4 handle in a 28px band", async () => {
    render(sheet)
    fireEvent.click(screen.getByText("open"))
    const dlg = await screen.findByRole("dialog")
    expect(dlg.className).toContain("max-h-[min(75dvh,calc(100vh-16px))]")
    expect(dlg.className).toContain("p-3")
    expect(dlg.className).toContain("rounded-t-[16px]")
    expect(dlg.className).toContain("data-[expanded]:duration-[240ms]")
    expect(dlg.className).toContain("data-[closed]:duration-[200ms]")
    expect(dlg.className).toContain("x-sheet")
    const band = dlg.querySelector('[data-slot="bottom-sheet-handle"]')!
    expect(band.className).toContain("h-7")
    expect(band.firstElementChild!.className).toContain("w-8")
    expect(band.firstElementChild!.className).toContain("h-1")
  })
  it("moves focus into the sheet and keeps Tab inside it", async () => {
    render(sheet)
    fireEvent.click(screen.getByText("open"))
    const dlg = await screen.findByRole("dialog")
    await waitFor(() => expect(dlg.contains(document.activeElement)).toBe(true))
    for (let i = 0; i < 4; i++) {
      fireEvent.keyDown(document.activeElement ?? dlg, { key: "Tab" })
      expect(dlg.contains(document.activeElement)).toBe(true)
    }
  })
  it("closes on Escape", async () => {
    render(sheet)
    fireEvent.click(screen.getByText("open"))
    const dlg = await screen.findByRole("dialog")
    fireEvent.keyDown(dlg, { key: "Escape" })
    await waitFor(() => expect(screen.queryByRole("dialog")?.hasAttribute("data-closed") ?? true).toBe(true))
  })
})
