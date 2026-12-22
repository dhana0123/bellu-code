import { join } from "node:path"
import { BrowserWindow, Menu, nativeTheme, screen, session, shell } from "electron"
import { basicAuthHeader } from "../server/credentials.ts"
import { classifyNavigation, isAllowedPermission } from "../policy.ts"
import { loadSaved, resolveBounds, writeSaved } from "./state.ts"

/** Background colours of the web app (--bellu-bg) so the window does not flash white. */
const BG_LIGHT = "#ffffff"
const BG_DARK = "#161616"

export interface MainWindowOptions {
  serverUrl: string
  /** Sent to the server as HTTP Basic. Absent when the server has no password. */
  password?: string
  preloadPath: string
  stateFile: string
  /** The first window restores the saved bounds; later ones let the OS place them. */
  restoreState: boolean
  /** Windows and Linux modern menu: no native title bar, the page draws it and the OS draws only the window buttons. */
  customChrome?: boolean
}

/** Applies the credential and permission rules to the session that every window shares. */
export function secureSession(serverUrl: string, password: string | undefined): void {
  const origin = new URL(serverUrl).origin
  const ses = session.defaultSession
  if (password) {
    const header = basicAuthHeader(password)
    // Only requests to the bundled server get the credential, never other origins.
    ses.webRequest.onBeforeSendHeaders({ urls: [`${origin}/*`] }, (details, callback) => {
      callback({ requestHeaders: { ...details.requestHeaders, Authorization: header } })
    })
  }
  ses.setPermissionRequestHandler((_wc, permission, callback) => callback(isAllowedPermission(permission)))
  ses.setPermissionCheckHandler((_wc, permission) => isAllowedPermission(permission))
}

export function createMainWindow(opts: MainWindowOptions): BrowserWindow {
  const origin = new URL(opts.serverUrl).origin
  const saved = opts.restoreState ? loadSaved(opts.stateFile) : null
  const { bounds, maximized } = resolveBounds(
    saved,
    screen.getAllDisplays().map((d) => d.workArea),
  )
  const win = new BrowserWindow({
    ...bounds,
    minWidth: 640,
    minHeight: 480,
    show: false,
    title: "Bellu Code",
    backgroundColor: nativeTheme.shouldUseDarkColors ? BG_DARK : BG_LIGHT,
    titleBarStyle: process.platform === "darwin" ? "hiddenInset" : opts.customChrome ? "hidden" : "default",
    ...(opts.customChrome && process.platform !== "darwin"
      ? {
          titleBarOverlay: {
            color: nativeTheme.shouldUseDarkColors ? BG_DARK : BG_LIGHT,
            symbolColor: nativeTheme.shouldUseDarkColors ? "#f4f4f4" : "#161616",
            height: 44,
          },
        }
      : {}),
    webPreferences: {
      preload: opts.preloadPath,
      contextIsolation: true,
      nodeIntegration: false,
      sandbox: true,
      webSecurity: true,
      spellcheck: true,
    },
  })

  const openExternal = (url: string) => {
    if (classifyNavigation(url, origin) === "external") void shell.openExternal(url)
  }
  const guard = (event: Electron.Event, url: string) => {
    const decision = classifyNavigation(url, origin)
    if (decision === "allow") return
    event.preventDefault()
    openExternal(url)
  }
  win.webContents.on("will-navigate", (e, url) => guard(e, url))
  win.webContents.on("will-redirect", (e, url) => guard(e, url))
  win.webContents.setWindowOpenHandler(({ url }) => {
    openExternal(url)
    return { action: "deny" }
  })
  win.webContents.on("context-menu", (_e, params) => {
    const template: Electron.MenuItemConstructorOptions[] = []
    if (params.misspelledWord) {
      for (const s of params.dictionarySuggestions.slice(0, 5)) {
        template.push({ label: s, click: () => win.webContents.replaceMisspelling(s) })
      }
      if (template.length) template.push({ type: "separator" })
    }
    if (params.isEditable) {
      template.push({ role: "cut" }, { role: "copy" }, { role: "paste" }, { role: "selectAll" })
    } else if (params.selectionText) {
      template.push({ role: "copy" }, { role: "selectAll" })
    }
    if (template.length) Menu.buildFromTemplate(template).popup({ window: win })
  })

  win.once("ready-to-show", () => {
    if (maximized) win.maximize()
    win.show()
  })

  if (opts.restoreState) {
    let timer: NodeJS.Timeout | undefined
    const save = () => {
      if (win.isDestroyed() || win.isMinimized() || win.isFullScreen()) return
      const b = win.isMaximized() ? win.getNormalBounds() : win.getBounds()
      writeSaved(opts.stateFile, { ...b, maximized: win.isMaximized() })
    }
    const later = () => {
      clearTimeout(timer)
      timer = setTimeout(save, 400)
    }
    win.on("resize", later)
    win.on("move", later)
    win.on("maximize", later)
    win.on("unmaximize", later)
    win.on("close", save)
  }

  void win.loadURL(opts.serverUrl)
  return win
}

export function preloadPath(): string {
  return join(__dirname, "../preload/index.js")
}
