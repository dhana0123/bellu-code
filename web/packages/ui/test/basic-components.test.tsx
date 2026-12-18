import { cleanup, render } from "@solidjs/testing-library"
import { afterEach, describe, expect, it } from "vitest"
import { Alert } from "../src/components/alert"
import { Badge } from "../src/components/badge"
import { Button } from "../src/components/button"
import { Card, CardTitle } from "../src/components/card"
import { Input } from "../src/components/input"
import { Separator } from "../src/components/separator"
import { Skeleton } from "../src/components/skeleton"
import { Textarea } from "../src/components/textarea"

afterEach(cleanup)
const el = (c: HTMLElement) => c.firstElementChild as HTMLElement

describe("basic components", () => {
  it("Button applies variant and size classes", () => {
    const { container } = render(() => <Button variant="destructive" size="lg">x</Button>)
    expect(el(container).className).toContain("bg-danger")
    expect(el(container).className).toContain("h-10")
    expect(el(container).className).toContain("ring-ring")
  })
  it("Button class override wins over base", () => {
    const { container } = render(() => <Button class="h-20 bg-accent">x</Button>)
    expect(el(container).className).toContain("h-20")
    expect(el(container).className).not.toContain("h-9")
    expect(el(container).className).not.toMatch(/(^| )bg-primary( |$)/)
  })
  it("disabled controls ignore pointer events", () => {
    const { container } = render(() => (
      <>
        <Button disabled>a</Button>
        <Input disabled />
        <Textarea disabled />
      </>
    ))
    for (const n of Array.from(container.children)) {
      expect((n as HTMLElement).className).toContain("disabled:pointer-events-none")
      expect((n as HTMLElement).hasAttribute("disabled")).toBe(true)
    }
  })
  it("legacy variant/size names still work", () => {
    const { container } = render(() => <Button variant="primary" size="md">x</Button>)
    expect(el(container).className).toContain("bg-primary")
  })
  it("Badge severity variants", () => {
    const { container } = render(() => <Badge variant="sev-critical">c</Badge>)
    expect(el(container).className).toContain("bg-sev-critical")
  })
  it("Card, Separator, Skeleton, Alert merge class", () => {
    const { container } = render(() => (
      <>
        <Card class="p-2"><CardTitle class="x-title">t</CardTitle></Card>
        <Separator class="bg-ring" />
        <Skeleton class="h-4" />
        <Alert variant="warning" class="mt-2">a</Alert>
      </>
    ))
    const [card, sep, sk, alert] = Array.from(container.children) as HTMLElement[]
    expect(card.className).toContain("p-2")
    expect(card.querySelector(".x-title")).not.toBeNull()
    expect(sep.className).toContain("bg-ring")
    expect(sep.className).not.toContain("bg-border")
    expect(sk.className).toContain("animate-pulse")
    expect(alert.getAttribute("role")).toBe("alert")
    expect(alert.className).toContain("bg-warning")
  })
  it("Input invalid sets aria-invalid", () => {
    const { container } = render(() => <Input invalid />)
    expect(el(container).getAttribute("aria-invalid")).toBe("true")
  })
})
