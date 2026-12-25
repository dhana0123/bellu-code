import { describe, expect, it } from "vitest"
import { createBodyQueue } from "./body-queue"

function fakeFrames() {
  let next = 1
  const cbs = new Map<number, () => void>()
  return {
    raf: (cb: () => void) => {
      const id = next++
      cbs.set(id, cb)
      return id
    },
    caf: (id: number) => void cbs.delete(id),
    get scheduled() {
      return cbs.size
    },
    step() {
      const all = [...cbs.entries()]
      cbs.clear()
      all.forEach(([, cb]) => cb())
    },
  }
}

describe("body queue", () => {
  it("mounts one body per frame, newest first", () => {
    const f = fakeFrames()
    const q = createBodyQueue(f.raf, f.caf)
    const ran: number[] = []
    for (const o of [1, 3, 2]) q.request(o, () => ran.push(o))
    expect(ran).toEqual([])
    f.step()
    expect(ran).toEqual([3])
    f.step()
    expect(ran).toEqual([3, 2])
    f.step()
    expect(ran).toEqual([3, 2, 1])
  })

  it("drops a cancelled request", () => {
    const f = fakeFrames()
    const q = createBodyQueue(f.raf, f.caf)
    const ran: number[] = []
    q.request(1, () => ran.push(1))
    const cancel = q.request(2, () => ran.push(2))
    cancel()
    f.step()
    f.step()
    expect(ran).toEqual([1])
  })

  it("stops scheduling when empty", () => {
    const f = fakeFrames()
    const q = createBodyQueue(f.raf, f.caf)
    q.request(1, () => {})
    f.step()
    expect(f.scheduled).toBe(0)
    q.request(1, () => {})()
    expect(f.scheduled).toBe(0)
  })
})
