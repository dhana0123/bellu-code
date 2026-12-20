import { readFileSync, writeFileSync, mkdirSync } from "node:fs"
import { dirname } from "node:path"

export interface Rect {
  x: number
  y: number
  width: number
  height: number
}

export interface SavedState extends Rect {
  maximized: boolean
}

export const DEFAULT_SIZE = { width: 1280, height: 800 } as const
const MIN_SIZE = { width: 640, height: 480 } as const

function isNumber(n: unknown): n is number {
  return typeof n === "number" && Number.isFinite(n)
}

/** Parses the stored file. Anything unexpected gives null. */
export function parseSaved(raw: unknown): SavedState | null {
  if (typeof raw !== "object" || raw === null) return null
  const r = raw as Record<string, unknown>
  if (!isNumber(r.x) || !isNumber(r.y) || !isNumber(r.width) || !isNumber(r.height)) return null
  if (r.width < MIN_SIZE.width || r.height < MIN_SIZE.height) return null
  return { x: r.x, y: r.y, width: r.width, height: r.height, maximized: r.maximized === true }
}

function intersects(a: Rect, b: Rect): boolean {
  return a.x < b.x + b.width && a.x + a.width > b.x && a.y < b.y + b.height && a.y + a.height > b.y
}

/**
 * The bounds to open with. The saved bounds are used only when they still
 * overlap a connected display. Otherwise the default size is used and the OS
 * places the window.
 */
export function resolveBounds(
  saved: SavedState | null,
  displays: readonly Rect[],
): { bounds: Partial<Rect> & { width: number; height: number }; maximized: boolean } {
  if (saved && displays.some((d) => intersects(saved, d))) {
    return { bounds: { x: saved.x, y: saved.y, width: saved.width, height: saved.height }, maximized: saved.maximized }
  }
  return { bounds: { ...DEFAULT_SIZE }, maximized: false }
}

export function loadSaved(file: string): SavedState | null {
  try {
    return parseSaved(JSON.parse(readFileSync(file, "utf8")))
  } catch {
    return null
  }
}

export function writeSaved(file: string, state: SavedState): void {
  try {
    mkdirSync(dirname(file), { recursive: true })
    writeFileSync(file, JSON.stringify(state))
  } catch {
    // Losing the window position is harmless.
  }
}
