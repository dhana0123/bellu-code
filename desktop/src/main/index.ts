import { join } from "node:path"
import { homedir } from "node:os"
import { app, BrowserWindow, dialog, Menu, shell } from "electron"
import { Events, type MenuStyle, type UpdateStatus } from "../shared/bridge.ts"
import { registerIpc } from "./ipc.ts"
import { addSecret, log, logDirectory, setupLogging } from "./logging.ts"
import { buildMenu } from "./menu.ts"
import { applyMenuStyle, readMenuStyle, runNativeAction, sendToWeb, writeMenuStyle, type ActionDeps } from "./actions.ts"
import { parseOpenLink } from "./policy.ts"
import { resolveBinaryPath } from "./server/binary.ts"
import { generatePassword } from "./server/credentials.ts"
import { freePort } from "./server/port.ts"
import { ServerStartError, Supervisor } from "./server/supervisor.ts"
import { startUpdater, type Updater } from "./updater.ts"
import { createMainWindow, preloadPath, secureSession } from "./windows/main-window.ts"

setupLogging()

const isDev = !app.isPackaged
const PROTOCOL = "bellu"

let serverUrl = ""
let password: string | undefined
let supervisor: Supervisor | undefined
let updater: Updater = { install: () => {}, check: () => {} }
let splash: BrowserWindow | undefined
let quitting = false
let serverStopped = false
let pendingOpen: string | undefined
let menuStyle: MenuStyle = "modern"

const actionDeps: ActionDeps = {
  newWindow: () => {
    if (serverUrl) openWindow()
  },
  openLogs: () => openLogs(),
  isDev,
}

function menuStyleFile(): string {
  return join(app.getPath("userData"), "menu-style.json")
}

function installMenu(): void {
  Menu.setApplicationMenu(
    buildMenu({
      run: (action) => runNativeAction(action, actionDeps),
      web: (action) => sendToWeb(action),
      style: menuStyle,
      setStyle: changeMenuStyle,
      isDev,
    }),
  )
}

function changeMenuStyle(style: MenuStyle): void {
  menuStyle = style
  writeMenuStyle(menuStyleFile(), style)
  installMenu()
  for (const w of BrowserWindow.getAllWindows()) if (w !== splash) applyMenuStyle(w, style)
  // The title bar type is fixed when a window is created, so the change takes effect after a restart.
  app.relaunch()
  app.quit()
}

// ---- single instance and deep links ------------------------------------------------------------------------------

if (!app.requestSingleInstanceLock()) {
  app.quit()
} else {
  app.on("second-instance", (_e, argv) => {
    const link = argv.find((a) => a.startsWith(`${PROTOCOL}://`))
    if (link) handleLink(link)
    focusOrCreate()
  })
}

app.on("open-url", (event, url) => {
  event.preventDefault()
  handleLink(url)
  if (serverUrl) focusOrCreate()
})

if (process.defaultApp && process.argv[1]) {
  app.setAsDefaultProtocolClient(PROTOCOL, process.execPath, [process.argv[1]])
} else {
  app.setAsDefaultProtocolClient(PROTOCOL)
}

function handleLink(url: string): void {
  const path = parseOpenLink(url)
  if (!path) return
  const win = BrowserWindow.getAllWindows().find((w) => !w.isDestroyed() && w !== splash)
  if (win && !win.webContents.isLoading()) win.webContents.send(Events.openProject, path)
  else pendingOpen = path
}

// ---- server ------------------------------------------------------------------------------------------------------

function broadcast(channel: string, payload: unknown): void {
  for (const w of BrowserWindow.getAllWindows()) if (w !== splash && !w.isDestroyed()) w.webContents.send(channel, payload)
}

/** Uses BELLU_DESKTOP_SERVER_URL when set (development), else starts the bundled server. */
async function startServer(): Promise<string> {
  const external = process.env.BELLU_DESKTOP_SERVER_URL?.trim()
  if (external) {
    password = process.env.BELLU_DESKTOP_SERVER_PASSWORD || undefined
    if (password) addSecret(password)
    return external.replace(/\/+$/, "")
  }
  password = generatePassword()
  addSecret(password)
  const binary = resolveBinaryPath({
    isPackaged: app.isPackaged,
    resourcesPath: process.resourcesPath,
    appPath: app.getAppPath(),
    platform: process.platform,
    env: process.env,
  })
  const sup = new Supervisor({
    binary,
    cwd: homedir(),
    password,
    parentPid: process.pid,
    pickPort: () => freePort(),
    onLine: (stream, line) => log.scope("server").info(`[${stream}] ${line}`),
  })
  sup.on("ready", (_url: string, restarted: boolean) => {
    if (restarted) log.warn("server restarted")
  })
  sup.on("failed", () => void onServerFailed())
  supervisor = sup
  return sup.start()
}

async function onServerFailed(): Promise<void> {
  if (quitting) return
  const choice = await showServerError(new ServerStartError("The Bellu server stopped and could not be restarted.", supervisor?.stderrTail() ?? []))
  if (choice === "quit") return void app.quit()
  try {
    const url = await supervisor!.start()
    serverUrl = url
    secureSession(url, password)
    for (const w of BrowserWindow.getAllWindows()) if (w !== splash) void w.loadURL(url)
  } catch (e) {
    log.error("restart failed", e)
    void onServerFailed()
  }
}

async function showServerError(err: unknown): Promise<"retry" | "quit"> {
  const tail = err instanceof ServerStartError ? err.tail.slice(-50).join("\n") : ""
  const message = err instanceof Error ? err.message : String(err)
  for (;;) {
    const r = await dialog.showMessageBox({
      type: "error",
      title: "Bellu Code",
      message: "Bellu Code could not start its server",
      detail: `${message}${tail ? `\n\n${tail}` : ""}`,
      buttons: ["Retry", "Open Logs", "Quit"],
      defaultId: 0,
      cancelId: 2,
    })
    if (r.response === 0) return "retry"
    if (r.response === 1) openLogs()
    else return "quit"
  }
}

function openLogs(): void {
  void shell.openPath(logDirectory())
}

// ---- windows -----------------------------------------------------------------------------------------------------

const SPLASH_HTML = `<!doctype html><meta charset="utf-8"><style>
html,body{margin:0;height:100%;background:#161616;color:#f4f4f4;font:14px system-ui,sans-serif;display:flex;align-items:center;justify-content:center;-webkit-app-region:drag}
.box{text-align:center}.name{font-size:20px;font-weight:600;margin-bottom:10px}.hint{opacity:.6}
</style><div class="box"><div class="name">Bellu Code</div><div class="hint">Starting…</div></div>`

function showSplash(): BrowserWindow {
  const w = new BrowserWindow({
    width: 360,
    height: 220,
    frame: false,
    resizable: false,
    movable: true,
    show: true,
    backgroundColor: "#161616",
    webPreferences: { sandbox: true, contextIsolation: true, nodeIntegration: false },
  })
  void w.loadURL(`data:text/html;charset=utf-8,${encodeURIComponent(SPLASH_HTML)}`)
  return w
}

let firstWindow = true

function openWindow(): BrowserWindow {
  const restoreState = firstWindow
  firstWindow = false
  const win = createMainWindow({
    serverUrl,
    password,
    preloadPath: preloadPath(),
    stateFile: join(app.getPath("userData"), "window-state.json"),
    restoreState,
    customChrome: process.platform !== "darwin" && menuStyle === "modern",
  })
  applyMenuStyle(win, menuStyle)
  win.webContents.on("did-finish-load", () => {
    if (pendingOpen) {
      win.webContents.send(Events.openProject, pendingOpen)
      pendingOpen = undefined
    }
  })
  return win
}

function focusOrCreate(): void {
  if (!serverUrl) return
  const win = BrowserWindow.getAllWindows().find((w) => w !== splash && !w.isDestroyed())
  if (!win) return void openWindow()
  if (win.isMinimized()) win.restore()
  win.focus()
}

// ---- lifecycle ---------------------------------------------------------------------------------------------------

async function main(): Promise<void> {
  await app.whenReady()
  menuStyle = readMenuStyle(menuStyleFile())
  installMenu()
  registerIpc({
    serverOrigin: () => (serverUrl ? new URL(serverUrl).origin : ""),
    installUpdate: () => updater.install(),
    checkUpdate: () => updater.check(),
    actions: actionDeps,
    getMenuStyle: () => menuStyle,
    setMenuStyle: changeMenuStyle,
  })

  splash = showSplash()
  for (;;) {
    try {
      serverUrl = await startServer()
      break
    } catch (e) {
      log.error("server start failed", e)
      splash.hide()
      if ((await showServerError(e)) === "quit") return void app.quit()
      splash.show()
    }
  }
  log.info(`server ready at ${serverUrl}`)
  secureSession(serverUrl, password)
  const launchLink = process.argv.find((a) => a.startsWith(`${PROTOCOL}://`))
  if (launchLink) handleLink(launchLink)

  const win = openWindow()
  log.info("main window created")
  win.once("show", () => {
    splash?.close()
    splash = undefined
  })
  updater = startUpdater((s: UpdateStatus) => broadcast(Events.updateStatus, s))
}

app.on("window-all-closed", () => {
  if (process.platform !== "darwin") app.quit()
})

app.on("activate", () => {
  if (serverUrl && BrowserWindow.getAllWindows().length === 0) openWindow()
})

// Stop the server before the app exits, then quit again.
app.on("before-quit", (event) => {
  quitting = true
  if (serverStopped || !supervisor) return
  event.preventDefault()
  serverStopped = true
  void supervisor.stop().finally(() => app.quit())
})

for (const sig of ["SIGINT", "SIGTERM"] as const) {
  process.on(sig, () => app.quit())
}

process.on("uncaughtException", (err) => {
  log.error("uncaught exception", err)
  const r = dialog.showMessageBoxSync({
    type: "error",
    title: "Bellu Code",
    message: "Bellu Code hit an unexpected error",
    detail: err.message,
    buttons: ["Restart", "Quit"],
    defaultId: 0,
    cancelId: 1,
  })
  if (r === 0) app.relaunch()
  app.quit()
})

if (app.hasSingleInstanceLock()) {
  void main().catch((e) => {
    log.error("startup failed", e)
    app.quit()
  })
}
