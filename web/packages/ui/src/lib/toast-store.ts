import { createStore, produce } from "solid-js/store"

export type ToastKind = "success" | "error" | "info"
export interface ToastItem {
  id: number
  kind: ToastKind
  message: string
  createdAt: number
  /** Milliseconds until the toast expires. */
  duration: number
  dismissed: boolean
}

export const DEFAULT_TOAST_DURATION = 5000
/** Time the exit transition runs before a dismissed toast leaves the store. */
export const TOAST_EXIT_MS = 150

/** Toasts still showing at `now`: not dismissed and younger than their duration, in creation order. */
export function activeToasts(list: readonly ToastItem[], now: number): ToastItem[] {
  return list.filter((t) => !t.dismissed && now - t.createdAt < t.duration).sort((a, b) => a.createdAt - b.createdAt || a.id - b.id)
}

const [toasts, setToasts] = createStore<ToastItem[]>([])
let nextId = 1

function remove(id: number) {
  setToasts((list) => list.filter((t) => t.id !== id))
}

export function dismiss(id: number) {
  const item = toasts.find((t) => t.id === id)
  if (!item || item.dismissed) return
  setToasts(
    (t) => t.id === id,
    produce((t) => {
      t.dismissed = true
    }),
  )
  setTimeout(() => remove(id), TOAST_EXIT_MS)
}

function add(kind: ToastKind, message: string, duration = DEFAULT_TOAST_DURATION): number {
  const id = nextId++
  setToasts((list) => [...list, { id, kind, message, createdAt: Date.now(), duration, dismissed: false }])
  setTimeout(() => dismiss(id), duration)
  return id
}

export const toast = {
  success: (message: string, duration?: number) => add("success", message, duration),
  error: (message: string, duration?: number) => add("error", message, duration),
  info: (message: string, duration?: number) => add("info", message, duration),
  dismiss,
}

export { toasts }
