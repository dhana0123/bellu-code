import { cleanup, render, screen } from "@solidjs/testing-library"
import { createSignal } from "solid-js"
import { afterEach, describe, expect, it, vi } from "vitest"
import { RequestError } from "../src/request-error"

afterEach(cleanup)

describe("RequestError", () => {
  it("renders a text label, role alert and a retry button", () => {
    const onRetry = vi.fn()
    render(() => <RequestError error={{ message: "Boom" }} onRetry={onRetry} />)
    expect(screen.getByRole("alert").textContent).toContain("Boom")
    screen.getByRole("button", { name: "Retry" }).click()
    expect(onRetry).toHaveBeenCalledOnce()
  })

  it("accepts a string error and omits retry without a handler", () => {
    render(() => <RequestError error="Nope" />)
    expect(screen.getByRole("alert").textContent).toBe("Nope")
    expect(screen.queryByRole("button")).toBeNull()
  })

  it("renders no banner without an error", () => {
    render(() => <RequestError>content</RequestError>)
    expect(screen.queryByRole("alert")).toBeNull()
    expect(screen.getByText("content")).toBeTruthy()
  })

  it("keeps children and user input while in error and after error clears", () => {
    const [err, setErr] = createSignal<string | null>(null)
    render(() => (
      <RequestError error={err()}>
        <input aria-label="name" />
      </RequestError>
    ))
    const input = screen.getByLabelText("name") as HTMLInputElement
    input.value = "typed"
    setErr("failed")
    expect(screen.getByRole("alert")).toBeTruthy()
    expect((screen.getByLabelText("name") as HTMLInputElement).value).toBe("typed")
    expect(screen.getByLabelText("name")).toBe(input)
    setErr(null)
    expect(screen.queryByRole("alert")).toBeNull()
    expect((screen.getByLabelText("name") as HTMLInputElement).value).toBe("typed")
  })
})
