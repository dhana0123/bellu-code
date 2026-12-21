import { afterEach, beforeEach, describe, expect, test, vi } from "vitest"
import type { SetupStatus } from "./logic"
import { createSetupState, type SetupApi } from "./state"

const status = (providers = 1, finished = false): SetupStatus => ({
  steps: { provider: providers > 0, intel: false, project: false },
  done: providers > 0 ? 1 : 0,
  providers,
  projects: 0,
  intel: { state: "signed_out", skipped: false },
  own_graph: false,
  finished,
  dismissed: false,
  source: { kind: "basic", label: "Basic" },
  online_lookups: false,
})

function fakeApi(over: Partial<SetupApi> = {}) {
  const api = {
    status: vi.fn(async () => status()),
    finish: vi.fn(async () => status(1, true)),
    skipIntel: vi.fn(async () => status()),
    dismiss: vi.fn(async () => status()),
    ...over,
  }
  return api
}

beforeEach(() => vi.useFakeTimers())
afterEach(() => vi.useRealTimers())

describe("createSetupState", () => {
  test("loads to ready", async () => {
    const api = fakeApi()
    const s = createSetupState(api)
    expect(s.state().type).toBe("loading")
    await s.load()
    expect(s.state()).toEqual({ type: "ready", status: status() })
    expect(api.finish).not.toHaveBeenCalled()
  })

  test("fails after 10 s without an answer and drops the late result", async () => {
    const api = fakeApi({ status: vi.fn(() => new Promise<SetupStatus>((r) => setTimeout(() => r(status()), 15_000))) })
    const s = createSetupState(api)
    const p = s.load()
    await vi.advanceTimersByTimeAsync(10_000)
    expect(s.state().type).toBe("failed")
    await vi.advanceTimersByTimeAsync(6000)
    await p
    expect(s.state().type).toBe("failed")
  })

  test("fails on error and retry recovers", async () => {
    const fn = vi.fn<() => Promise<SetupStatus>>().mockRejectedValueOnce(new Error("x")).mockResolvedValue(status())
    const s = createSetupState(fakeApi({ status: fn }))
    await s.load()
    expect(s.state().type).toBe("failed")
    const p = s.retry()
    expect(s.state().type).toBe("loading")
    await p
    expect(s.state().type).toBe("ready")
  })

  test("polls every 2 s while active and stops when inactive", async () => {
    const api = fakeApi()
    const s = createSetupState(api)
    await s.load()
    s.poll(true)
    await vi.advanceTimersByTimeAsync(4100)
    expect(api.status).toHaveBeenCalledTimes(3)
    s.poll(false)
    await vi.advanceTimersByTimeAsync(10_000)
    expect(api.status).toHaveBeenCalledTimes(3)
  })

  test("a failed poll keeps the last ready status", async () => {
    const fn = vi.fn<() => Promise<SetupStatus>>().mockResolvedValueOnce(status()).mockRejectedValue(new Error("x"))
    const s = createSetupState(fakeApi({ status: fn }))
    await s.load()
    s.poll(true)
    await vi.advanceTimersByTimeAsync(2100)
    expect(s.state().type).toBe("ready")
    s.dispose()
  })

  test("action refetches status on success", async () => {
    const fn = vi.fn<() => Promise<SetupStatus>>().mockResolvedValueOnce(status()).mockResolvedValue(status(1, true))
    const api = fakeApi({ status: fn })
    const s = createSetupState(api)
    await s.load()
    expect(await s.finish()).toEqual({ ok: true })
    expect(fn).toHaveBeenCalledTimes(2)
    const st = s.state()
    expect(st.type === "ready" && st.status.finished).toBe(true)
  })

  test("action error is surfaced and does not refetch", async () => {
    const err = new Error("boom")
    const api = fakeApi({ dismiss: vi.fn(async () => Promise.reject(err)) })
    const s = createSetupState(api)
    await s.load()
    expect(await s.dismiss()).toEqual({ ok: false, error: err })
    expect(s.actionError()).toBe(err)
    expect(api.status).toHaveBeenCalledTimes(1)
    expect(s.state().type).toBe("ready")
  })
})
