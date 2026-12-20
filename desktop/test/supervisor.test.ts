import { EventEmitter } from "node:events"
import { PassThrough } from "node:stream"
import type { ChildProcess } from "node:child_process"
import fc from "fast-check"
import { describe, expect, it } from "vitest"
import { RestartLimiter, MAX_RESTARTS, WINDOW_MS } from "../src/main/server/restart-limiter.ts"
import { ServerStartError, Supervisor, type SpawnFn } from "../src/main/server/supervisor.ts"
import { basicAuthHeader, generatePassword, SERVER_USER } from "../src/main/server/credentials.ts"
import { freePort } from "../src/main/server/port.ts"
import { resolveBinaryPath } from "../src/main/server/binary.ts"

class FakeChild extends EventEmitter {
  stdout = new PassThrough()
  stderr = new PassThrough()
  signals: string[] = []
  exited = false
  /** When false, SIGTERM is ignored (only SIGKILL ends the process). */
  constructor(private readonly honoursTerm = true) {
    super()
  }
  kill(sig: string = "SIGTERM"): boolean {
    this.signals.push(sig)
    if (sig === "SIGKILL" || this.honoursTerm) this.exit()
    return true
  }
  exit(code = 0): void {
    if (this.exited) return
    this.exited = true
    queueMicrotask(() => this.emit("exit", code, null))
  }
}

interface Harness {
  sup: Supervisor
  children: FakeChild[]
  spawns: { args: string[]; env: Record<string, string | undefined> }[]
  setHealthy: (ok: boolean) => void
}

function harness(opts: { healthy?: boolean; honoursTerm?: boolean; readyTimeoutMs?: number; ports?: number[] } = {}): Harness {
  let healthy = opts.healthy ?? true
  const children: FakeChild[] = []
  const spawns: Harness["spawns"] = []
  const ports = [...(opts.ports ?? [41001, 41002, 41003])]
  let clock = 0
  const spawn: SpawnFn = (_cmd, args, options) => {
    const c = new FakeChild(opts.honoursTerm ?? true)
    children.push(c)
    spawns.push({ args, env: options.env as Record<string, string | undefined> })
    return c as unknown as ChildProcess
  }
  const sup = new Supervisor({
    binary: "/bin/bellu",
    cwd: "/home/me",
    password: "p".repeat(43),
    parentPid: 1234,
    pickPort: async () => ports.shift() ?? 41999,
    env: { PATH: "/usr/bin" },
    spawn,
    fetch: (async () => {
      if (!healthy) throw new Error("ECONNREFUSED")
      return new Response("{}", { status: 200 })
    }) as typeof fetch,
    now: () => clock,
    sleep: async (ms) => {
      clock += ms
      await new Promise((r) => setImmediate(r))
    },
    readyTimeoutMs: opts.readyTimeoutMs ?? 2000,
    pollIntervalMs: 100,
    killGraceMs: 5000,
  })
  return { sup, children, spawns, setHealthy: (ok) => (healthy = ok) }
}

const tick = () => new Promise((r) => setImmediate(r))
async function until(cond: () => boolean): Promise<void> {
  for (let i = 0; i < 500 && !cond(); i++) await tick()
  if (!cond()) throw new Error("condition not reached")
}

describe("Supervisor", () => {
  it("starts bellu serve on loopback with the password and parent pid in the environment", async () => {
    const h = harness()
    const url = await h.sup.start()
    expect(url).toBe("http://127.0.0.1:41001")
    expect(h.spawns[0]!.args).toEqual(["serve", "--hostname", "127.0.0.1", "--port", "41001"])
    expect(h.spawns[0]!.env.BELLU_PASSWORD).toBe("p".repeat(43))
    expect(h.spawns[0]!.env.BELLU_PARENT_PID).toBe("1234")
    expect(h.spawns[0]!.args.join(" ")).not.toContain("p".repeat(43))
    expect(h.sup.state).toBe("ready")
  })

  it("fails with the stderr tail when the server exits before it is ready", async () => {
    const h = harness({ healthy: false })
    const p = h.sup.start()
    await until(() => h.children.length === 1)
    h.children[0]!.stderr.write("error: invalid configuration\n")
    await tick()
    h.children[0]!.exit(1)
    const err = await p.catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ServerStartError)
    expect((err as ServerStartError).tail).toContain("error: invalid configuration")
    expect(h.sup.state).toBe("failed")
  })

  it("times out when the server never answers, and kills it", async () => {
    const h = harness({ healthy: false, readyTimeoutMs: 1000 })
    const err = await h.sup.start().catch((e: unknown) => e)
    expect((err as Error).message).toMatch(/did not answer within 1 seconds/)
    expect(h.children[0]!.signals).toContain("SIGKILL")
  })

  it("moves to a new port once when the first one is taken", async () => {
    const h = harness({ healthy: false })
    const p = h.sup.start()
    await until(() => h.children.length === 1)
    h.children[0]!.stderr.write("bellu: cannot bind 127.0.0.1:41001: address already in use\n")
    await tick()
    h.setHealthy(true)
    h.children[0]!.exit(1)
    expect(await p).toBe("http://127.0.0.1:41002")
    expect(h.children).toHaveLength(2)
  })

  it("keeps only the last 50 stderr lines", async () => {
    const h = harness()
    await h.sup.start()
    for (let i = 0; i < 80; i++) h.children[0]!.stderr.write(`line ${i}\n`)
    await tick()
    const tail = h.sup.stderrTail()
    expect(tail).toHaveLength(50)
    expect(tail[0]).toBe("line 30")
    expect(tail[49]).toBe("line 79")
  })

  it("restarts after unexpected exits and gives up after more than 3 within 60 s", async () => {
    const h = harness()
    const failed = new Promise<void>((r) => h.sup.once("failed", () => r()))
    const restarts: boolean[] = []
    h.sup.on("ready", (_u: string, restarted: boolean) => restarted && restarts.push(true))
    await h.sup.start()
    for (let i = 0; i < 3; i++) {
      h.children.at(-1)!.exit(2)
      await until(() => restarts.length === i + 1)
    }
    expect(h.children).toHaveLength(4)
    h.children.at(-1)!.exit(2)
    await failed
    expect(h.sup.state).toBe("failed")
    expect(h.children).toHaveLength(4)
  })

  it("stops with SIGTERM when the server honours it", async () => {
    const h = harness()
    await h.sup.start()
    await h.sup.stop()
    expect(h.children[0]!.signals).toEqual(["SIGTERM"])
    expect(h.sup.state).toBe("stopped")
  })

  it("kills the server when it ignores SIGTERM for the grace period", async () => {
    const h = harness({ honoursTerm: false })
    await h.sup.start()
    await h.sup.stop()
    expect(h.children[0]!.signals).toEqual(["SIGTERM", "SIGKILL"])
    expect(h.children).toHaveLength(1) // a requested stop is not restarted
  })
})

describe("RestartLimiter", () => {
  it("fails exactly when more than MAX_RESTARTS exits fall within the window (property)", () => {
    fc.assert(
      fc.property(fc.array(fc.integer({ min: 0, max: 90_000 }), { minLength: 1, maxLength: 12 }), (gaps) => {
        const limiter = new RestartLimiter()
        let t = 0
        const times: number[] = []
        for (const g of gaps) {
          t += g
          times.push(t)
          const result = limiter.record(t)
          const recent = times.filter((x) => t - x < WINDOW_MS).length
          if ((result === null) !== recent > MAX_RESTARTS) return false
          if (result === null) return true // the supervisor stops recording once failed
        }
        return true
      }),
      { numRuns: 500 },
    )
  })
  it("backs off 250, 500, 1000 ms", () => {
    const l = new RestartLimiter()
    expect([l.record(0), l.record(1), l.record(2), l.record(3)]).toEqual([250, 500, 1000, null])
  })
})

describe("credentials, port and binary", () => {
  it("generates long, distinct passwords", () => {
    const a = generatePassword()
    const b = generatePassword()
    expect(a).not.toBe(b)
    expect(Buffer.from(a, "base64url")).toHaveLength(32)
  })
  it("builds the Basic header the server expects", () => {
    const h = basicAuthHeader("pw")
    expect(Buffer.from(h.replace("Basic ", ""), "base64").toString()).toBe(`${SERVER_USER}:pw`)
  })
  it("finds a free loopback port", async () => {
    const p = await freePort()
    expect(p).toBeGreaterThan(0)
    expect(p).toBeLessThan(65536)
  })
  it("resolves the binary for packaged and development runs", () => {
    const base = { resourcesPath: "/opt/app/resources", appPath: "/repo/desktop", env: {} }
    expect(resolveBinaryPath({ ...base, isPackaged: true, platform: "linux" })).toBe("/opt/app/resources/bin/bellu")
    expect(resolveBinaryPath({ ...base, isPackaged: true, platform: "win32" })).toMatch(/bin[\\/]bellu\.exe$/)
    expect(resolveBinaryPath({ ...base, isPackaged: false, platform: "linux" })).toBe("/repo/dist/bellu")
    expect(resolveBinaryPath({ ...base, isPackaged: true, platform: "linux", env: { BELLU_BIN: "/x/bellu" } })).toBe("/x/bellu")
  })
})
