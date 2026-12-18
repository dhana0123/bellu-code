import { cleanup, render, screen } from "@solidjs/testing-library"
import fc from "fast-check"
import { afterEach, describe, expect, it } from "vitest"
import { Logo } from "../src/components/logo"
import { Progress } from "../src/components/progress"
import { ScrollArea } from "../src/components/scroll-area"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "../src/components/table"
afterEach(cleanup)

describe("Table", () => {
  it("renders semantic table parts and merges class", () => {
    render(() => (
      <Table class="extra">
        <TableHeader><TableRow><TableHead class="h">Name</TableHead></TableRow></TableHeader>
        <TableBody><TableRow><TableCell class="c">Ada</TableCell></TableRow></TableBody>
      </Table>
    ))
    expect(screen.getByRole("table").className).toContain("extra")
    expect(screen.getByRole("columnheader", { name: "Name" }).className).toContain("h")
    expect(screen.getByRole("cell", { name: "Ada" }).className).toContain("c")
  })
})

describe("ScrollArea", () => {
  it("renders children, is keyboard focusable and takes class", () => {
    render(() => <ScrollArea class="h-10" data-testid="s">hi</ScrollArea>)
    const el = screen.getByTestId("s")
    expect(el.textContent).toBe("hi")
    expect(el.tabIndex).toBe(0)
    expect(el.className).toContain("h-10")
  })
})

describe("Logo", () => {
  it("renders the mark with brand tile", () => {
    render(() => <Logo class="size-8" />)
    const svg = screen.getByRole("img", { name: "Bellu Code" })
    expect(svg.getAttribute("viewBox")).toBe("0 0 419 419")
    expect(svg.getAttribute("class")).toContain("size-8")
  })
  it("label variant switches wordmark colour by dark class", () => {
    const { container } = render(() => <Logo variant="label" />)
    const label = container.querySelector('[data-part="label"]')!
    expect(label.getAttribute("class")).toBe("fill-black dark:fill-white")
  })
})

describe("Progress", () => {
  it("is determinate with a clamped width", () => {
    render(() => <Progress value={40} />)
    const bar = screen.getByRole("progressbar")
    expect(bar.getAttribute("aria-valuenow")).toBe("40")
    expect((bar.firstElementChild as HTMLElement).style.width).toBe("40%")
  })
  it("is indeterminate without a value and uses the keyframes class", () => {
    const { container } = render(() => <Progress class="x" />)
    const bar = screen.getByRole("progressbar")
    expect(bar.hasAttribute("aria-valuenow")).toBe(false)
    expect(bar.className).toContain("x")
    expect(container.querySelector(".progress-indeterminate")).not.toBeNull()
  })
  it("property: width always within 0..100%", () => {
    fc.assert(
      fc.property(fc.integer({ min: -500, max: 500 }), (v) => {
        const { unmount } = render(() => <Progress value={v} />)
        const w = parseFloat((screen.getByRole("progressbar").firstElementChild as HTMLElement).style.width)
        unmount()
        return w >= 0 && w <= 100
      }),
      { numRuns: 30 },
    )
  })
})
