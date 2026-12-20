import { EventEmitter } from "node:events"
import { spawn as nodeSpawn, type ChildProcess, type SpawnOptions } from "node:child_process"
import { basicAuthHeader } from "./credentials.ts"
import { RestartLimiter } from "./restart-limiter.ts"

export type SpawnFn = (command: string, args: string[], options: SpawnOptions) => ChildProcess

export type SupervisorState = "idle" | "starting" | "ready" | "stopping" | "stopped" | "failed"

export interface SupervisorOptions {
  binary: string
  cwd: string
  password: string
  /** Process id the server watches. The server shuts down when it is gone. */
  parentPid: number
  pickPort: () => Promise<number>
  env?: Record<string, string | undefined>
  spawn?: SpawnFn
  fetch?: typeof fetch
  now?: () => number
  sleep?: (ms: number) => Promise<void>
  onLine?: (stream: "stdout" | "stderr", line: string) => void
  readyTimeoutMs?: number
  pollIntervalMs?: number
  killGraceMs?: number
}

export class ServerStartError extends Error {
  constructor(
    message: string,
    readonly tail: string[],
  ) {
    super(message)
    this.name = "ServerStartError"
  }
}

class PortInUseError extends ServerStartError {}

const TAIL_LINES = 50
const PORT_IN_USE = /address already in use|only one usage of each socket|cannot bind/i

interface Launch {
  child: ChildProcess
  exited: boolean
  exitedPromise: Promise<void>
}

/**
 * Runs `bellu serve` on a loopback port and keeps it running.
 *
 * Events: "state" (SupervisorState), "ready" (url, restarted), "failed" (Error).
 */
export class Supervisor extends EventEmitter {
  private readonly opts: SupervisorOptions
  private readonly limiter = new RestartLimiter()
  private launch_?: Launch
  private port = 0
  private stopRequested = false
  private tail: string[] = []
  private _state: SupervisorState = "idle"

  constructor(opts: SupervisorOptions) {
    super()
    this.opts = opts
  }

  get state(): SupervisorState {
    return this._state
  }

  get url(): string {
    return `http://127.0.0.1:${this.port}`
  }

  /** The last lines the server wrote to stderr. */
  stderrTail(): string[] {
    return [...this.tail]
  }

  /** Starts the server and resolves with its URL once it answers. */
  async start(): Promise<string> {
    if (this._state === "starting" || this._state === "ready" || this._state === "stopping") {
      throw new Error(`cannot start while ${this._state}`)
    }
    this.stopRequested = false
    this.tail = []
    this.setState("starting")
    let port = await this.opts.pickPort()
    for (let attempt = 0; ; attempt++) {
      try {
        await this.launch(port)
        break
      } catch (err) {
        // The port was taken between choosing it and binding it: try one other port.
        if (err instanceof PortInUseError && attempt === 0) {
          port = await this.opts.pickPort()
          continue
        }
        this.setState("failed")
        throw err
      }
    }
    this.setState("ready")
    this.emit("ready", this.url, false)
    return this.url
  }

  /** Stops the server: a graceful signal first, a kill after the grace period. */
  async stop(): Promise<void> {
    this.stopRequested = true
    const l = this.launch_
    if (!l || l.exited) {
      this.setState("stopped")
      return
    }
    this.setState("stopping")
    const grace = this.opts.killGraceMs ?? 5000
    l.child.kill("SIGTERM")
    const sleep = this.sleep()
    const outcome = await Promise.race([l.exitedPromise.then(() => "exited"), sleep(grace).then(() => "timeout")])
    if (outcome === "timeout") {
      l.child.kill("SIGKILL")
      await Promise.race([l.exitedPromise, sleep(1000)])
    }
    this.setState("stopped")
  }

  private sleep(): (ms: number) => Promise<void> {
    return this.opts.sleep ?? ((ms) => new Promise((r) => setTimeout(r, ms)))
  }

  private now(): number {
    return (this.opts.now ?? Date.now)()
  }

  private setState(s: SupervisorState): void {
    if (this._state === s) return
    this._state = s
    this.emit("state", s)
  }

  /** Spawns the server and waits until it answers. Throws when it exits or times out first. */
  private async launch(port: number): Promise<void> {
    this.port = port
    const spawnFn = this.opts.spawn ?? nodeSpawn
    const env = {
      ...(this.opts.env ?? process.env),
      BELLU_PASSWORD: this.opts.password,
      BELLU_PARENT_PID: String(this.opts.parentPid),
    }
    const child = spawnFn(this.opts.binary, ["serve", "--hostname", "127.0.0.1", "--port", String(port)], {
      cwd: this.opts.cwd,
      env,
      stdio: ["ignore", "pipe", "pipe"],
      windowsHide: true,
    })
    let markExited!: () => void
    const exitedPromise = new Promise<void>((r) => (markExited = r))
    const l: Launch = { child, exited: false, exitedPromise }
    this.launch_ = l
    this.pipe(child, "stdout")
    this.pipe(child, "stderr")
    child.once("error", (err) => {
      this.pushTail(`spawn error: ${err.message}`)
      l.exited = true
      markExited()
    })
    child.once("exit", () => {
      l.exited = true
      markExited()
      // Only a server that was running is restarted; a failed start is reported by waitReady.
      if (this._state === "ready" && this.launch_ === l && !this.stopRequested) void this.recover()
    })
    try {
      await this.waitReady(l)
    } catch (err) {
      if (!l.exited) {
        child.kill("SIGKILL")
        await Promise.race([exitedPromise, this.sleep()(1000)])
      }
      throw err
    }
  }

  private async waitReady(l: Launch): Promise<void> {
    const timeout = this.opts.readyTimeoutMs ?? 30_000
    const poll = this.opts.pollIntervalMs ?? 100
    const doFetch = this.opts.fetch ?? fetch
    const url = `${this.url}/api/info`
    const headers = { Authorization: basicAuthHeader(this.opts.password) }
    const deadline = this.now() + timeout
    let lastProblem = ""
    while (this.now() < deadline) {
      if (l.exited) {
        const tail = this.stderrTail()
        const text = tail.join("\n")
        if (PORT_IN_USE.test(text)) throw new PortInUseError("the port is already in use", tail)
        throw new ServerStartError("the server exited before it was ready", tail)
      }
      try {
        const res = await doFetch(url, { headers, signal: AbortSignal.timeout(1000) })
        if (res.ok) return
        lastProblem = `GET /api/info answered ${res.status}`
      } catch (err) {
        lastProblem = err instanceof Error ? `${err.name}: ${err.message}` : String(err) // often "not listening yet"
      }
      await this.sleep()(poll)
    }
    const why = lastProblem ? ` (last check: ${lastProblem})` : ""
    throw new ServerStartError(`the server did not answer within ${Math.round(timeout / 1000)} seconds${why}`, this.stderrTail())
  }

  /** Restarts after an unexpected exit, within the limits of the RestartLimiter. */
  private async recover(): Promise<void> {
    for (;;) {
      const delay = this.limiter.record(this.now())
      if (delay === null) {
        this.setState("failed")
        this.emit("failed", new ServerStartError("the server keeps exiting", this.stderrTail()))
        return
      }
      this.setState("starting")
      await this.sleep()(delay)
      if (this.stopRequested) return
      try {
        await this.launch(this.port)
      } catch {
        if (this.stopRequested) return
        continue
      }
      if (this.stopRequested) return
      this.setState("ready")
      this.emit("ready", this.url, true)
      return
    }
  }

  private pipe(child: ChildProcess, stream: "stdout" | "stderr"): void {
    const src = child[stream]
    if (!src) return
    let partial = ""
    src.on("data", (chunk: Buffer | string) => {
      const parts = (partial + chunk.toString()).split(/\r?\n/)
      partial = parts.pop() ?? ""
      for (const line of parts) this.line(stream, line)
    })
    src.on("end", () => {
      if (partial) this.line(stream, partial)
      partial = ""
    })
  }

  private line(stream: "stdout" | "stderr", line: string): void {
    if (stream === "stderr") this.pushTail(line)
    this.opts.onLine?.(stream, line)
  }

  private pushTail(line: string): void {
    this.tail.push(line)
    if (this.tail.length > TAIL_LINES) this.tail.splice(0, this.tail.length - TAIL_LINES)
  }
}
