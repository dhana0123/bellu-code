import { existsSync, renameSync, rmSync } from "node:fs"
import { dirname, basename, extname, join } from "node:path"
import log from "electron-log/main"
import { redact } from "./redact.ts"

const MAX_SIZE = 5 * 1024 * 1024
const MAX_FILES = 5

const secrets: string[] = []

/** Registers a value that must never reach the log file. */
export function addSecret(value: string): void {
  secrets.push(value)
}

/** main.log is the live file. When it is full, main.1.log … main.4.log hold the older ones. */
function rotate(oldLogFile: { path: string }): void {
  const file = oldLogFile.path
  const dir = dirname(file)
  const ext = extname(file)
  const stem = basename(file, ext)
  const numbered = (n: number) => join(dir, `${stem}.${n}${ext}`)
  try {
    rmSync(numbered(MAX_FILES - 1), { force: true })
    for (let n = MAX_FILES - 2; n >= 1; n--) {
      if (existsSync(numbered(n))) renameSync(numbered(n), numbered(n + 1))
    }
    renameSync(file, numbered(1))
  } catch {
    // Rotation must never stop the app.
  }
}

export function setupLogging(): typeof log {
  log.transports.file.maxSize = MAX_SIZE
  log.transports.file.archiveLogFn = rotate
  log.transports.console.level = process.env.NODE_ENV === "development" ? "debug" : "warn"
  log.hooks.push((message) => {
    message.data = message.data.map((d) => {
      if (typeof d === "string") return redact(d, secrets)
      if (d instanceof Error) return redact(d.stack ?? d.message, secrets)
      return redact(typeof d === "object" ? JSON.stringify(d) : String(d), secrets)
    })
    return message
  })
  log.initialize()
  return log
}

export function logDirectory(): string {
  const f = log.transports.file.getFile().path
  return dirname(f)
}

export { log }
