import { afterEach, beforeEach, describe, expect, test, vi } from "vitest"
import { createRoot, createSignal } from "solid-js"
import { anchorDelta, createFollow, selectionInside, SETTLE_MS } from "./use-follow"

class FakeRO {
  static instances: FakeRO[] = []
  observed: Element[] = []
  disconnected = false
  constructor(public cb: () => void) {
    FakeRO.instances.push(this)
  }
  observe(el: Element) {
    this.observed.push(el)
  }
  unobserve() {}
  disconnect() {
    this.disconnected = true
  }
  fire() {
    this.cb()
  }
}

const g = globalThis as { ResizeObserver?: unknown }
let originalRO: unknown

beforeEach(() => {
  originalRO = g.ResizeObserver
  FakeRO.instances = []
  g.ResizeObserver = FakeRO
})
afterEach(() => {
  g.ResizeObserver = originalRO
})

function makeScroller(initial: { scrollHeight: number; clientHeight: number; scrollTop: number }) {
  const state = { ...initial }
  const el = document.createElement("div")
  Object.defineProperty(el, "scrollHeight", { get: () => state.scrollHeight, configurable: true })
  Object.defineProperty(el, "clientHeight", { get: () => state.clientHeight, configurable: true })
  Object.defineProperty(el, "scrollTop", {
    get: () => state.scrollTop,
    set: (v: number) => {
      state.scrollTop = Math.max(0, Math.min(v, state.scrollHeight - state.clientHeight))
    },
    configurable: true,
  })
  const content = document.createElement("div")
  el.appendChild(content)
  return { el, content, state }
}

function setup(opts: { paused?: () => boolean; onChange?: (f: boolean) => void } = {}) {
  const s = makeScroller({ scrollHeight: 1000, clientHeight: 400, scrollTop: 600 })
  let dispose!: () => void
  const follow = createRoot((d) => {
    dispose = d
    const f = createFollow({
      scroller: () => s.el,
      content: () => s.content,
      paused: opts.paused ?? (() => false),
      onFollowingChange: opts.onChange,
    })
    f.attach()
    return f
  })
  return { ...s, follow, dispose }
}

describe("createFollow", () => {
  test("pins to bottom when the observer fires while following", () => {
    const t = setup()
    t.state.scrollHeight = 1500
    FakeRO.instances[0].fire()
    expect(t.el.scrollTop).toBe(1100)
    t.dispose()
  })

  test("observes both content and scroller", () => {
    const t = setup()
    expect(FakeRO.instances[0].observed).toEqual([t.content, t.el])
    t.dispose()
  })

  test("does not repin while paused", () => {
    let paused = true
    const t = setup({ paused: () => paused })
    t.state.scrollHeight = 1500
    FakeRO.instances[0].fire()
    expect(t.el.scrollTop).toBe(600)
    paused = false
    FakeRO.instances[0].fire()
    expect(t.el.scrollTop).toBe(1100)
    t.dispose()
  })

  test("does not repin after the user scrolled up", () => {
    const t = setup()
    t.el.dispatchEvent(new WheelEvent("wheel", { deltaY: -20 }))
    expect(t.follow.following()).toBe(false)
    t.state.scrollHeight = 1500
    FakeRO.instances[0].fire()
    expect(t.el.scrollTop).toBe(600)
    t.dispose()
  })

  test("wheel up inside [data-scrollable] is ignored", () => {
    const t = setup()
    const inner = document.createElement("pre")
    inner.setAttribute("data-scrollable", "")
    t.content.appendChild(inner)
    inner.dispatchEvent(new WheelEvent("wheel", { deltaY: -20, bubbles: true }))
    expect(t.follow.following()).toBe(true)
    t.dispose()
  })

  test("wheel down does not pause", () => {
    const t = setup()
    t.el.dispatchEvent(new WheelEvent("wheel", { deltaY: 20 }))
    expect(t.follow.following()).toBe(true)
    t.dispose()
  })

  test("works when ResizeObserver is undefined", () => {
    g.ResizeObserver = undefined
    const t = setup()
    expect(FakeRO.instances).toHaveLength(0)
    expect(t.follow.following()).toBe(true)
    t.el.dispatchEvent(new WheelEvent("wheel", { deltaY: -5 }))
    expect(t.follow.following()).toBe(false)
    t.dispose()
  })

  test("cleanup disconnects observer and removes wheel listener", () => {
    const t = setup()
    t.dispose()
    expect(FakeRO.instances[0].disconnected).toBe(true)
    t.el.dispatchEvent(new WheelEvent("wheel", { deltaY: -20 }))
    expect(t.follow.following()).toBe(true)
  })

  test("programmatic scroll event does not pause", () => {
    const t = setup()
    t.state.scrollHeight = 2000
    FakeRO.instances[0].fire() // pins to 1600, records programmatic
    // Simulate layout shift making the position look far from bottom, then the scroll event.
    t.state.scrollHeight = 3000
    t.follow.onScroll()
    expect(t.follow.following()).toBe(true)
    t.dispose()
  })

  test("scroll beyond threshold pauses, returning within resumes; callback once per change", () => {
    const onChange = vi.fn()
    const t = setup({ onChange })
    t.state.scrollTop = 500 // distance 100 > 80
    t.follow.onScroll()
    expect(t.follow.following()).toBe(false)
    t.follow.onScroll()
    expect(onChange).toHaveBeenCalledTimes(1)
    expect(onChange).toHaveBeenLastCalledWith(false)
    t.state.scrollTop = 520 // distance 80
    t.follow.onScroll()
    expect(t.follow.following()).toBe(true)
    expect(onChange).toHaveBeenCalledTimes(2)
    expect(onChange).toHaveBeenLastCalledWith(true)
    t.dispose()
  })

  test("jump resumes following and scrolls to bottom", () => {
    const onChange = vi.fn()
    const t = setup({ onChange })
    t.state.scrollTop = 100
    t.follow.onScroll()
    expect(t.follow.following()).toBe(false)
    t.follow.jump()
    expect(t.follow.following()).toBe(true)
    expect(t.el.scrollTop).toBe(600)
    expect(onChange.mock.calls).toEqual([[false], [true]])
    t.dispose()
  })
})

describe("settle window, overflow-anchor and selection", () => {
  function setupStream(paused: () => boolean = () => false) {
    const s = makeScroller({ scrollHeight: 1000, clientHeight: 400, scrollTop: 600 })
    document.body.appendChild(s.el)
    const [streaming, setStreaming] = createSignal(true)
    let dispose!: () => void
    const follow = createRoot((d) => {
      dispose = d
      const f = createFollow({ scroller: () => s.el, content: () => s.content, paused, streaming })
      f.attach()
      return f
    })
    return { ...s, follow, setStreaming, dispose }
  }

  function select(node: Node) {
    node.textContent = "hello"
    const range = document.createRange()
    range.selectNodeContents(node)
    const sel = document.getSelection()!
    sel.removeAllRanges()
    sel.addRange(range)
  }

  afterEach(() => {
    vi.useRealTimers()
    document.getSelection()?.removeAllRanges()
    document.body.innerHTML = ""
  })

  test("pins during the settle window after the stream ends", () => {
    vi.useFakeTimers()
    const t = setupStream()
    t.setStreaming(false)
    vi.advanceTimersByTime(SETTLE_MS - 100)
    t.state.scrollHeight = 1500
    FakeRO.instances[0].fire()
    expect(t.el.scrollTop).toBe(1100)
    t.dispose()
  })

  test("a scroll up inside the settle window is honored", () => {
    vi.useFakeTimers()
    const t = setupStream()
    t.setStreaming(false)
    vi.advanceTimersByTime(100)
    t.el.dispatchEvent(new WheelEvent("wheel", { deltaY: -20 }))
    t.state.scrollHeight = 1500
    FakeRO.instances[0].fire()
    expect(t.el.scrollTop).toBe(600)
    t.dispose()
  })

  test("does not pin after the window when paused", () => {
    vi.useFakeTimers()
    let paused = false
    const t = setupStream(() => paused)
    t.setStreaming(false)
    vi.advanceTimersByTime(SETTLE_MS + 50)
    paused = true
    t.state.scrollHeight = 1500
    FakeRO.instances[0].fire()
    expect(t.el.scrollTop).toBe(600)
    t.dispose()
  })

  test("overflowAnchor is none while following and auto while paused", () => {
    const t = setupStream()
    expect(t.el.style.overflowAnchor).toBe("none")
    t.state.scrollTop = 100
    t.follow.onScroll()
    expect(t.el.style.overflowAnchor).toBe("auto")
    t.follow.jump()
    expect(t.el.style.overflowAnchor).toBe("none")
    t.dispose()
  })

  test("selection inside the scroller stops pinning and unfollows while moving", () => {
    const t = setupStream()
    select(t.content)
    expect(selectionInside(t.el)).toBe(true)
    t.state.scrollHeight = 1500
    FakeRO.instances[0].fire()
    expect(t.el.scrollTop).toBe(600)
    expect(t.follow.following()).toBe(false)
    t.dispose()
  })

  test("selection outside the scroller is ignored", () => {
    const t = setupStream()
    const outside = document.createElement("p")
    document.body.appendChild(outside)
    select(outside)
    expect(selectionInside(t.el)).toBe(false)
    t.state.scrollHeight = 1500
    FakeRO.instances[0].fire()
    expect(t.el.scrollTop).toBe(1100)
    expect(t.follow.following()).toBe(true)
    t.dispose()
  })

  test("selection made while content moves unfollows via selectionchange", () => {
    const t = setupStream()
    select(t.content)
    document.dispatchEvent(new Event("selectionchange"))
    expect(t.follow.following()).toBe(false)
    t.dispose()
  })
})

describe("anchor", () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => vi.useRealTimers())

  /** Header whose viewport offset follows layout: headerY - scrollTop. */
  function withHeader(t: ReturnType<typeof setup>, headerY: { v: number }) {
    const header = document.createElement("button")
    t.content.appendChild(header)
    document.body.appendChild(t.el)
    t.el.getBoundingClientRect = () => ({ top: 0 }) as DOMRect
    header.getBoundingClientRect = () => ({ top: headerY.v - t.state.scrollTop }) as DOMRect
    return header
  }

  test("anchorDelta is the offset drift", () => {
    expect(anchorDelta(40, 55)).toBe(15)
    expect(anchorDelta(40, 40)).toBe(0)
  })

  test("keeps the header offset within 1px after growth above it", () => {
    const t = setup()
    t.state.scrollTop = 300
    const y = { v: 500 }
    const header = withHeader(t, y)
    const before = y.v - t.state.scrollTop
    t.follow.anchor(header, () => {
      y.v += 120
      t.state.scrollHeight += 120
    })
    t.state.scrollHeight += 50
    FakeRO.instances[0].fire()
    expect(Math.abs(y.v - t.state.scrollTop - before)).toBeLessThanOrEqual(1)
    vi.advanceTimersByTime(600)
    t.dispose()
  })

  test("does not pin while anchoring and restores follow at the end", () => {
    const t = setup()
    const y = { v: 100 }
    const header = withHeader(t, y)
    t.follow.anchor(header, () => {
      t.state.scrollHeight += 200
    })
    FakeRO.instances[0].fire()
    expect(t.state.scrollTop).toBe(600)
    t.state.scrollTop = 800
    vi.advanceTimersByTime(150)
    expect(t.follow.following()).toBe(true)
    t.dispose()
  })

  test("detaches when not at the end afterwards", () => {
    const t = setup()
    const y = { v: 100 }
    const header = withHeader(t, y)
    t.follow.anchor(header, () => {
      t.state.scrollHeight += 600
    })
    vi.advanceTimersByTime(150)
    expect(t.follow.following()).toBe(false)
    t.dispose()
  })

  test("ends at the 500ms cap while resizes keep arriving", () => {
    const t = setup()
    const y = { v: 100 }
    const header = withHeader(t, y)
    t.follow.anchor(header, () => {})
    for (let i = 0; i < 8; i++) {
      vi.advanceTimersByTime(70)
      FakeRO.instances[0].fire()
    }
    vi.advanceTimersByTime(10)
    t.state.scrollHeight += 100
    FakeRO.instances[0].fire() // no longer anchoring: pins
    expect(t.state.scrollTop).toBe(t.state.scrollHeight - t.state.clientHeight)
    t.dispose()
  })

  test("a removed header ends the interval cleanly", () => {
    const t = setup()
    const y = { v: 100 }
    const header = withHeader(t, y)
    t.follow.anchor(header, () => header.remove())
    expect(() => FakeRO.instances[0].fire()).not.toThrow()
    expect(t.follow.following()).toBe(true)
    t.dispose()
  })

  test("corrections do not flip following through onScroll", () => {
    const t = setup()
    t.state.scrollTop = 300
    t.follow.jump()
    t.state.scrollTop = 300
    const y = { v: 500 }
    const header = withHeader(t, y)
    t.follow.anchor(header, () => {
      y.v += 100
      t.state.scrollHeight += 100
    })
    t.follow.onScroll()
    vi.advanceTimersByTime(150)
    expect(t.state.scrollTop).toBe(400)
    t.dispose()
  })

  test("without ResizeObserver run() is called directly", () => {
    g.ResizeObserver = undefined
    const t = setup()
    const run = vi.fn()
    t.follow.anchor(document.createElement("button"), run)
    expect(run).toHaveBeenCalledTimes(1)
    t.dispose()
  })
})
