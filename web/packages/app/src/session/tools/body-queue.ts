import { createContext } from "solid-js"

export interface BodyQueue {
  /** Requests a mount. `mount` runs inside an animation frame. Returns a cancel function. */
  request(order: number, mount: () => void): () => void
}

type Raf = (cb: () => void) => number
type Caf = (id: number) => void

const defaultRaf: Raf = (cb) => {
  const g = globalThis as { requestAnimationFrame?: Raf }
  if (typeof g.requestAnimationFrame === "function") return g.requestAnimationFrame(cb)
  return setTimeout(cb, 16) as unknown as number
}

const defaultCaf: Caf = (id) => {
  const g = globalThis as { cancelAnimationFrame?: Caf; requestAnimationFrame?: Raf }
  if (typeof g.requestAnimationFrame === "function" && typeof g.cancelAnimationFrame === "function") {
    g.cancelAnimationFrame(id)
    return
  }
  clearTimeout(id as unknown as ReturnType<typeof setTimeout>)
}

interface Entry {
  order: number
  seq: number
  mount: () => void
}

/**
 * Mounts at most one requested body per frame. The request with the largest `order` runs first, so the
 * bottom-most (newest) body becomes interactive before the ones above it.
 */
export function createBodyQueue(raf: Raf = defaultRaf, caf: Caf = defaultCaf): BodyQueue {
  const pending: Entry[] = []
  let frame: number | undefined
  let seq = 0

  const tick = () => {
    frame = undefined
    let best = -1
    for (let i = 0; i < pending.length; i++) {
      const e = pending[i]!
      const b = best < 0 ? undefined : pending[best]!
      // Ties go to the later request.
      if (!b || e.order > b.order || (e.order === b.order && e.seq > b.seq)) best = i
    }
    if (best < 0) return
    const [entry] = pending.splice(best, 1)
    if (pending.length > 0) frame = raf(tick)
    entry!.mount()
  }

  return {
    request(order, mount) {
      const entry: Entry = { order, seq: seq++, mount }
      pending.push(entry)
      if (frame === undefined) frame = raf(tick)

      return () => {
        const index = pending.indexOf(entry)
        if (index >= 0) pending.splice(index, 1)
        if (pending.length === 0 && frame !== undefined) {
          caf(frame)
          frame = undefined
        }
      }
    },
  }
}

export const BodyQueueContext = createContext<BodyQueue | undefined>(undefined)
