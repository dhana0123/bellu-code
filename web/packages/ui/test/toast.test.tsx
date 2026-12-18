import { cleanup, render, screen } from "@solidjs/testing-library"
import fc from "fast-check"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { Toaster } from "../src/components/toast"
import { activeToasts, toast, toasts, type ToastItem } from "../src/lib/toast-store"

beforeEach(() => vi.useFakeTimers())
afterEach(() => {
  vi.runAllTimers()
  vi.useRealTimers()
  cleanup()
})

describe("Toaster", () => {
  it("shows a message in the polite live region", () => {
    render(() => <Toaster />)
    toast.success("Saved")
    const region = screen.getByRole("status")
    expect(region.getAttribute("aria-live")).toBe("polite")
    expect(region.textContent).toContain("Saved")
  })

  it("expires after 5 seconds", () => {
    render(() => <Toaster />)
    toast.info("Heads up")
    vi.advanceTimersByTime(4900)
    expect(screen.getByRole("status").textContent).toContain("Heads up")
    vi.advanceTimersByTime(100 + 150)
    expect(screen.getByRole("status").textContent).not.toContain("Heads up")
  })

  it("dismiss button removes the toast", () => {
    render(() => <Toaster />)
    toast.error("Failed")
    screen.getByRole("button", { name: "Dismiss" }).click()
    vi.advanceTimersByTime(150)
    expect(screen.getByRole("status").textContent).not.toContain("Failed")
    expect(toasts.length).toBe(0)
  })
})

describe("activeToasts", () => {
  const item = (id: number, createdAt: number, duration: number, dismissed: boolean): ToastItem => ({
    id,
    kind: "info",
    message: "m",
    createdAt,
    duration,
    dismissed,
  })
  // Feature: bellu-app-ui-rebuild, Property 11: Toast expiry. **Validates: Requirements 2.7**
  it("returns exactly the undismissed, unexpired toasts in creation order", () => {
    fc.assert(
      fc.property(
        fc.array(fc.record({ c: fc.nat(10000), d: fc.integer({ min: 1, max: 10000 }), x: fc.boolean() }), { maxLength: 20 }),
        fc.nat(20000),
        (rows, now) => {
          const list = rows.map((r, i) => item(i, r.c, r.d, r.x))
          const out = activeToasts(list, now)
          const expected = list.filter((t) => !t.dismissed && now - t.createdAt < t.duration)
          expect(out.map((t) => t.id).sort()).toEqual(expected.map((t) => t.id).sort())
          for (let i = 1; i < out.length; i++) expect(out[i].createdAt).toBeGreaterThanOrEqual(out[i - 1].createdAt)
        },
      ),
    )
  })
})
