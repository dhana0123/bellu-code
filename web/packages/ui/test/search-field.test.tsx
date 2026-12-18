import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library"
import { createSignal } from "solid-js"
import { afterEach, describe, expect, it, vi } from "vitest"
import { Popover, PopoverContent, PopoverTrigger } from "../src/components/popover"
import { SearchField } from "../src/components/search-field"

afterEach(cleanup)

function Harness(props: { onKey?: (e: KeyboardEvent) => void; expanded?: boolean }) {
  const [v, setV] = createSignal("")
  return (
    <SearchField
      value={v()}
      placeholder="Search sessions"
      expanded={props.expanded ?? false}
      controls="results"
      activeDescendant="opt-1"
      onInput={setV}
      onFocus={() => {}}
      onKeyDown={(e) => props.onKey?.(e)}
      onClear={() => setV("")}
    />
  )
}

describe("SearchField", () => {
  it("exposes combobox ARIA", () => {
    render(() => <Harness expanded />)
    const box = screen.getByRole("combobox")
    expect(box.getAttribute("aria-autocomplete")).toBe("list")
    expect(box.getAttribute("aria-expanded")).toBe("true")
    expect(box.getAttribute("aria-controls")).toBe("results")
    expect(box.getAttribute("aria-activedescendant")).toBe("opt-1")
    expect(box.closest("[data-component=search-field]")?.className).toContain("h-9")
  })

  it("shows the clear button only with text and clears on click", () => {
    render(() => <Harness />)
    expect(screen.queryByRole("button", { name: "Clear search" })).toBeNull()
    const box = screen.getByRole("combobox") as HTMLInputElement
    fireEvent.input(box, { target: { value: "abc" } })
    fireEvent.click(screen.getByRole("button", { name: "Clear search" }))
    expect(box.value).toBe("")
    expect(screen.queryByRole("button", { name: "Clear search" })).toBeNull()
  })

  it("forwards key events", () => {
    const onKey = vi.fn()
    render(() => <Harness onKey={onKey} />)
    fireEvent.keyDown(screen.getByRole("combobox"), { key: "ArrowDown" })
    expect(onKey).toHaveBeenCalledTimes(1)
  })
})

describe("Popover", () => {
  it("opens a floating panel with the panel style and slide-in", async () => {
    render(() => (
      <Popover>
        <PopoverTrigger>open</PopoverTrigger>
        <PopoverContent>body</PopoverContent>
      </Popover>
    ))
    fireEvent.click(screen.getByText("open"))
    const body = await waitFor(() => screen.getByText("body"))
    const cls = body.className
    expect(cls).toContain("rounded-xl")
    expect(cls).toContain("shadow-float")
    expect(cls).toContain("slide-in-from-top-2")
    expect(cls).toContain("duration-150")
  })
})
