import { describe, expect, test } from "bun:test"
import { loadIdle, transitionLoad, type LoadState } from "./machine"

describe("transitionLoad", () => {
  test("load issues one request and starts the timer", () => {
    const t = transitionLoad(loadIdle, { type: "load" })
    expect(t.state.status).toBe("loading")
    expect(t.effects.filter((e) => e.type === "request")).toHaveLength(1)
    expect(t.effects.some((e) => e.type === "timer.start")).toBe(true)
  })
  test("retry from error re-issues once; extra presses while loading do nothing", () => {
    const err: LoadState = { status: "error" }
    const first = transitionLoad(err, { type: "retry" })
    expect(first.state.status).toBe("loading")
    expect(first.effects.filter((e) => e.type === "request")).toHaveLength(1)
    expect(transitionLoad(first.state, { type: "retry" }).effects).toHaveLength(0)
  })
  test("timeout moves loading to timeout and a late success is ignored", () => {
    const loading = transitionLoad(loadIdle, { type: "load" }).state
    const timeout = transitionLoad(loading, { type: "timed.out" }).state
    expect(timeout.status).toBe("timeout")
    expect(transitionLoad(timeout, { type: "succeeded" }).state).toBe(timeout)
    expect(transitionLoad(timeout, { type: "retry" }).state.status).toBe("loading")
  })
  test("failure keeps its message", () => {
    const loading = transitionLoad(loadIdle, { type: "load" }).state
    expect(transitionLoad(loading, { type: "failed", message: "x" }).state).toEqual({ status: "error", message: "x" })
  })
})
