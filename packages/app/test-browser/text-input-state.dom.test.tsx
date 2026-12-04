import { describe, expect, test } from "bun:test"

// Requirements 6.2, 6.6, 6.7: state attributes the brand CSS keys off (happy-dom, via app preload).
// The CSS rules themselves are covered in packages/ui/src/forms/inputs-brand.test.ts.

describe("DOM state attributes", () => {
  const mount = async (props: Record<string, unknown>) => {
    const { render } = await import("solid-js/web")
    const { createComponent } = await import("solid-js")
    const { TextInput } = await import("@bellucode/ui/text-input")
    const host = document.createElement("div")
    document.body.append(host)
    const dispose = render(() => createComponent(TextInput, props as never), host)
    return { host, dispose, root: host.querySelector<HTMLElement>('[data-component="text-input-v2"]')!, input: host.querySelector("input")! }
  }

  test("default input has no disabled/invalid attributes", async () => {
    const m = await mount({ value: "abc" })
    expect(m.root.hasAttribute("data-disabled")).toBe(false)
    expect(m.root.hasAttribute("data-invalid")).toBe(false)
    expect(m.root.dataset.surface).toBe("base")
    m.dispose()
  })

  test("disabled input sets data-disabled, disables the control and keeps its value", async () => {
    const m = await mount({ value: "keep", disabled: true })
    expect(m.root.hasAttribute("data-disabled")).toBe(true)
    expect(m.input.disabled).toBe(true)
    expect(m.input.value).toBe("keep")
    m.dispose()
  })

  test("invalid input sets data-invalid and aria-invalid and keeps its value", async () => {
    const m = await mount({ value: "bad", invalid: true })
    expect(m.root.hasAttribute("data-invalid")).toBe(true)
    expect(m.input.getAttribute("aria-invalid")).toBe("true")
    expect(m.input.value).toBe("bad")
    m.dispose()
  })

  test("inline appearance and invisible surface are exposed as data attributes", async () => {
    const a = await mount({ appearance: "inline" })
    expect(a.root.dataset.appearance).toBe("inline")
    a.dispose()
    const b = await mount({ surface: "invisible" })
    expect(b.root.dataset.surface).toBe("invisible")
    b.dispose()
  })
})
