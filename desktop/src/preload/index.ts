import { contextBridge, ipcRenderer } from "electron"
import { Channels, Events, type BelluDesktop, type UpdateStatus, type WebAction } from "../shared/bridge.ts"

// Sandboxed preload: this file is bundled to one CommonJS file and may import only "electron".

const info = ipcRenderer.sendSync(Channels.getInfo) as { platform: BelluDesktop["platform"]; version: string } | null

function subscribe<T>(channel: string, cb: (value: T) => void): () => void {
  const handler = (_e: Electron.IpcRendererEvent, value: T) => cb(value)
  ipcRenderer.on(channel, handler)
  return () => ipcRenderer.removeListener(channel, handler)
}

if (info) {
  const api: BelluDesktop = {
    platform: info.platform,
    version: info.version,
    openDirectory: () => ipcRenderer.invoke(Channels.openDirectory),
    openExternal: (url) => ipcRenderer.invoke(Channels.openExternal, url),
    showItemInFolder: (path) => ipcRenderer.invoke(Channels.showItemInFolder, path),
    onUpdateStatus: (cb) => subscribe<UpdateStatus>(Events.updateStatus, cb),
    installUpdate: () => ipcRenderer.invoke(Channels.installUpdate),
    checkUpdate: () => ipcRenderer.invoke(Channels.checkUpdate),
    onOpenProject: (cb) => subscribe<string>(Events.openProject, cb),
    runAction: (action) => ipcRenderer.invoke(Channels.runAction, action),
    onWebAction: (cb) => subscribe<WebAction>(Events.webAction, cb),
    getMenuStyle: () => ipcRenderer.invoke(Channels.getMenuStyle),
    setMenuStyle: (style) => ipcRenderer.invoke(Channels.setMenuStyle, style),
  }
  contextBridge.exposeInMainWorld("belluDesktop", api)
  // Lets the app keep its header clear of the macOS window buttons.
  window.addEventListener("DOMContentLoaded", () => {
    document.documentElement.dataset.desktopPlatform = info.platform
  })
}
