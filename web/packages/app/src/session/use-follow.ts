import { createEffect, createSignal, onCleanup, type Accessor } from "solid-js"
import { shouldFollow } from "./view-helpers"

export interface FollowOptions {
  scroller: () => HTMLElement | undefined
  content: () => HTMLElement | undefined
  paused: () => boolean
  /** True while a stream is producing content. Enables the settle window and selection pause. */
  streaming?: () => boolean
  onFollowingChange?: (following: boolean) => void
}

export interface Follow {
  following: Accessor<boolean>
  /** Resume following and scroll to the bottom. */
  jump(): void
  /** Call from onScroll of the scroller. */
  onScroll(): void
  /** Record the scroller's current scrollTop as programmatic so the next matching scroll event is ignored. */
  markProgrammatic(): void
  /** Call once both elements are mounted; registers observers/listeners and the cleanup. */
  attach(): void
  /** Fallback entry for environments without ResizeObserver; call when content counts change. */
  nudge(): void
  /**
   * Run a layout-changing toggle while keeping `header` at the same viewport
   * offset. Pinning is suspended until the layout settles (100 ms quiet, 500 ms cap).
   */
  anchor(header: HTMLElement, run: () => void): void
}

/** Quiet time after the last correction that ends an anchor interval. */
export const ANCHOR_QUIET_MS = 100
/** Upper bound of an anchor interval. */
export const ANCHOR_MAX_MS = 500

/** Scroll correction needed to move a header from offset `now` back to `before`. */
export function anchorDelta(before: number, now: number): number {
  return now - before
}

/** How long after a stream ends resizes still count as content in motion. */
export const SETTLE_MS = 300

/** True when the document selection is non-collapsed and anchored inside the scroller. */
export function selectionInside(scroller: HTMLElement): boolean {
  if (typeof document === "undefined") return false
  const sel = document.getSelection()
  if (!sel || sel.isCollapsed || sel.rangeCount === 0) return false
  const node = sel.anchorNode
  return !!node && scroller.contains(node)
}

/** True when the wheel target sits inside a nested element that scrolls on its own. */
function inNestedScrollable(target: EventTarget | null, scroller: HTMLElement): boolean {
  if (!(target instanceof Element)) return false
  if (target.closest("[data-scrollable]")) return true
  let el: Element | null = target
  while (el && el !== scroller) {
    if (el instanceof HTMLElement && el.scrollHeight > el.clientHeight) {
      const oy = typeof getComputedStyle === "function" ? getComputedStyle(el).overflowY : ""
      if (oy === "auto" || oy === "scroll") return true
    }
    el = el.parentElement
  }
  return false
}

export function createFollow(opts: FollowOptions): Follow {
  const [following, setFollowingSignal] = createSignal(true)
  let lastProgrammatic: number | undefined

  const setFollowing = (next: boolean) => {
    if (following() === next) return
    setFollowingSignal(next)
    opts.onFollowingChange?.(next)
  }

  const pin = () => {
    const el = opts.scroller()
    if (!el) return
    const before = el.scrollTop
    el.scrollTop = el.scrollHeight
    // Read back: the browser clamps the assigned value. Only a changed
    // position produces a scroll event to ignore.
    lastProgrammatic = el.scrollTop !== before ? el.scrollTop : undefined
  }

  const onWheel = (e: WheelEvent) => {
    if (e.deltaY >= 0) return
    const el = opts.scroller()
    if (!el || inNestedScrollable(e.target, el)) return
    setFollowing(false)
  }

  let settleUntil = 0
  let wasStreaming = false
  const moving = () => !!opts.streaming?.() || Date.now() <= settleUntil

  let attached = false
  let observing = false

  interface Anchor {
    header: HTMLElement
    before: number
    wasFollowing: boolean
    quiet?: ReturnType<typeof setTimeout>
    cap?: ReturnType<typeof setTimeout>
  }
  let active: Anchor | undefined

  const offsetOf = (header: HTMLElement, scroller: HTMLElement) =>
    header.getBoundingClientRect().top - scroller.getBoundingClientRect().top

  const endAnchor = () => {
    const a = active
    if (!a) return
    active = undefined
    clearTimeout(a.quiet)
    clearTimeout(a.cap)
    const el = opts.scroller()
    if (!el) return
    setFollowing(shouldFollow(el) ? a.wasFollowing : false)
  }

  const correct = (a: Anchor) => {
    const el = opts.scroller()
    if (!el || !a.header.isConnected) {
      endAnchor()
      return
    }
    const delta = anchorDelta(a.before, offsetOf(a.header, el))
    if (delta !== 0) {
      const before = el.scrollTop
      el.scrollTop = before + delta
      lastProgrammatic = el.scrollTop !== before ? el.scrollTop : undefined
    }
    clearTimeout(a.quiet)
    a.quiet = setTimeout(endAnchor, ANCHOR_QUIET_MS)
  }

  return {
    following,
    jump() {
      setFollowing(true)
      pin()
    },
    onScroll() {
      const el = opts.scroller()
      if (!el) return
      if (lastProgrammatic !== undefined && el.scrollTop === lastProgrammatic) {
        lastProgrammatic = undefined
        return
      }
      lastProgrammatic = undefined
      setFollowing(shouldFollow(el))
    },
    markProgrammatic() {
      const el = opts.scroller()
      if (el) lastProgrammatic = el.scrollTop
    },
    attach() {
      const scroller = opts.scroller()
      const content = opts.content()
      if (attached || !scroller || !content) return
      attached = true

      scroller.addEventListener("wheel", onWheel, { passive: true })

      createEffect(() => {
        scroller.style.overflowAnchor = following() ? "none" : "auto"
      })
      createEffect(() => {
        const now = !!opts.streaming?.()
        if (wasStreaming && !now) settleUntil = Date.now() + SETTLE_MS
        wasStreaming = now
      })

      const onSelection = () => {
        if (following() && moving() && selectionInside(scroller)) setFollowing(false)
      }
      document.addEventListener("selectionchange", onSelection)
      let ro: ResizeObserver | undefined
      if (typeof ResizeObserver !== "undefined") {
        ro = new ResizeObserver(() => {
          if (active) {
            correct(active)
            return
          }
          if (!following() || opts.paused()) return
          if (moving() && selectionInside(scroller)) {
            setFollowing(false)
            return
          }
          pin()
        })
        ro.observe(content)
        ro.observe(scroller)
        observing = true
      }
      onCleanup(() => {
        const a = active
        active = undefined
        if (a) {
          clearTimeout(a.quiet)
          clearTimeout(a.cap)
        }
        observing = false
        ro?.disconnect()
        scroller.removeEventListener("wheel", onWheel)
        document.removeEventListener("selectionchange", onSelection)
        attached = false
      })
    },
    nudge() {
      if (following() && !opts.paused() && !active) queueMicrotask(pin)
    },
    anchor(header, run) {
      const el = opts.scroller()
      if (!el || !observing || !header.isConnected) {
        run()
        return
      }
      endAnchor()
      const a: Anchor = { header, before: offsetOf(header, el), wasFollowing: following() }
      active = a
      a.cap = setTimeout(endAnchor, ANCHOR_MAX_MS)
      a.quiet = setTimeout(endAnchor, ANCHOR_QUIET_MS)
      try {
        run()
      } finally {
        // Layout is often already updated synchronously; correct once now.
        if (active === a) correct(a)
      }
    },
  }
}
