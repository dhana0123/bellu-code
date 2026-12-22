import { existsSync } from "node:fs"
import { app, dialog, ipcMain, shell, BrowserWindow } from "electron"
import { Channels, type MenuStyle } from "../shared/bridge.ts"
import { isNativeAction, runNativeAction, type ActionDeps } from "./actions.ts"
import { isTrustedSender, isValidPath, parseExternalUrl } from "./policy.ts"

export interface IpcDeps {
  serverOrigin: () => string
  installUpdate: () => void
  checkUpdate: () => void
  actions: ActionDeps
  getMenuStyle: () => MenuStyle
  setMenuStyle: (style: MenuStyle) => void
}

/** Registers the handlers behind window.belluDesktop. Every call checks who sent it and what it carries. */
export function registerIpc(deps: IpcDeps): void {
  const trusted = (e: Electron.IpcMainInvokeEvent | Electron.IpcMainEvent): boolean =>
    isTrustedSender(e.senderFrame?.url, deps.serverOrigin())

  ipcMain.on(Channels.getInfo, (e) => {
    e.returnValue = trusted(e) ? { platform: process.platform, version: app.getVersion() } : null
  })

  ipcMain.handle(Channels.openDirectory, async (e) => {
    if (!trusted(e)) throw new Error("untrusted sender")
    const win = BrowserWindow.fromWebContents(e.sender)
    const options: Electron.OpenDialogOptions = { properties: ["openDirectory", "createDirectory"] }
    const result = win ? await dialog.showOpenDialog(win, options) : await dialog.showOpenDialog(options)
    return result.canceled ? null : (result.filePaths[0] ?? null)
  })

  ipcMain.handle(Channels.openExternal, async (e, raw: unknown) => {
    if (!trusted(e)) throw new Error("untrusted sender")
    const url = parseExternalUrl(raw)
    if (!url) throw new Error("only http and https URLs can be opened")
    await shell.openExternal(url.toString())
  })

  ipcMain.handle(Channels.showItemInFolder, (e, p: unknown) => {
    if (!trusted(e)) throw new Error("untrusted sender")
    if (!isValidPath(p) || !existsSync(p)) throw new Error("not an existing absolute path")
    shell.showItemInFolder(p)
  })

  ipcMain.handle(Channels.installUpdate, (e) => {
    if (!trusted(e)) throw new Error("untrusted sender")
    deps.installUpdate()
  })
  ipcMain.handle(Channels.checkUpdate, (e) => {
    if (!trusted(e)) throw new Error("untrusted sender")
    deps.checkUpdate()
  })

  ipcMain.handle(Channels.runAction, (e, action: unknown) => {
    if (!trusted(e)) throw new Error("untrusted sender")
    if (!isNativeAction(action)) throw new Error("unknown action")
    runNativeAction(action, deps.actions, e.sender)
  })

  ipcMain.handle(Channels.getMenuStyle, (e) => {
    if (!trusted(e)) throw new Error("untrusted sender")
    return deps.getMenuStyle()
  })

  ipcMain.handle(Channels.setMenuStyle, (e, style: unknown) => {
    if (!trusted(e)) throw new Error("untrusted sender")
    if (style !== "modern" && style !== "classic") throw new Error("unknown menu style")
    deps.setMenuStyle(style)
  })
}
