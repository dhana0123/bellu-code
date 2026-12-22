import { existsSync, readFileSync, writeFileSync } from "node:fs"
import { app, BrowserWindow, shell, type WebContents } from "electron"
import { Events, type MenuStyle, type NativeAction, type WebAction } from "../shared/bridge.ts"

export const DOCS_URL = "https://github.com/dhana0123/bellu-code#readme"

export interface ActionDeps {
  newWindow: () => void
  openLogs: () => void
  isDev: boolean
}

const NATIVE_ACTIONS: readonly NativeAction[] = [
  "new-window", "undo", "redo", "cut", "copy", "paste", "select-all", "reload", "force-reload",
  "zoom-in", "zoom-out", "zoom-reset", "fullscreen", "devtools", "minimize", "close-window", "quit", "docs", "logs",
]

export function isNativeAction(value: unknown): value is NativeAction {
  return typeof value === "string" && (NATIVE_ACTIONS as readonly string[]).includes(value)
}

/** The window a menu click belongs to: the one that asked, else the focused one, else any app window. */
export function targetWindow(wc?: WebContents): BrowserWindow | undefined {
  const asked = wc ? BrowserWindow.fromWebContents(wc) : null
  if (asked && !asked.isDestroyed()) return asked
  return BrowserWindow.getFocusedWindow() ?? BrowserWindow.getAllWindows().find((w) => !w.isDestroyed() && w.isVisible()) ?? undefined
}

/** Asks the page of a window to carry out a menu item (navigation, folder dialog). */
export function sendToWeb(action: WebAction, wc?: WebContents): void {
  targetWindow(wc)?.webContents.send(Events.webAction, action)
}

const ZOOM_STEP = 0.5

/** Carries out a menu item on a window. Used by the native menu bar and by the page's own menu. */
export function runNativeAction(action: NativeAction, deps: ActionDeps, wc?: WebContents): void {
  const win = targetWindow(wc)
  const contents = win?.webContents
  switch (action) {
    case "new-window": return deps.newWindow()
    case "logs": return deps.openLogs()
    case "docs": return void shell.openExternal(DOCS_URL)
    case "quit": return app.quit()
    case "undo": return contents?.undo()
    case "redo": return contents?.redo()
    case "cut": return contents?.cut()
    case "copy": return contents?.copy()
    case "paste": return contents?.paste()
    case "select-all": return contents?.selectAll()
    case "reload": return contents?.reload()
    case "force-reload": return contents?.reloadIgnoringCache()
    case "zoom-in": return contents?.setZoomLevel(contents.getZoomLevel() + ZOOM_STEP)
    case "zoom-out": return contents?.setZoomLevel(contents.getZoomLevel() - ZOOM_STEP)
    case "zoom-reset": return contents?.setZoomLevel(0)
    case "fullscreen": return win?.setFullScreen(!win.isFullScreen())
    case "devtools": return deps.isDev ? contents?.toggleDevTools() : undefined
    case "minimize": return win?.minimize()
    case "close-window": return win?.close()
  }
}

// ---- menu style --------------------------------------------------------------------------------------------------

export function readMenuStyle(file: string): MenuStyle {
  try {
    if (existsSync(file)) {
      const v = (JSON.parse(readFileSync(file, "utf8")) as { style?: unknown }).style
      if (v === "classic" || v === "modern") return v
    }
  } catch {}
  return "modern"
}

export function writeMenuStyle(file: string, style: MenuStyle): void {
  try {
    writeFileSync(file, JSON.stringify({ style }))
  } catch {}
}

/** The native menu bar is visible only in classic style. macOS always has its menu bar at the top of the screen. */
export function applyMenuStyle(win: BrowserWindow, style: MenuStyle): void {
  if (process.platform === "darwin" || win.isDestroyed()) return
  win.setAutoHideMenuBar(false)
  win.setMenuBarVisibility(style === "classic")
}
