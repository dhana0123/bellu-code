import { existsSync } from "node:fs"
import { join } from "node:path"
import { app } from "electron"
import { autoUpdater } from "electron-updater"
import type { UpdateStatus } from "../shared/bridge.ts"
import { log } from "./logging.ts"
import { updatesEnabled } from "./updater-policy.ts"

const SIX_HOURS = 6 * 60 * 60 * 1000

export interface Updater {
  install(): void
}


/** Checks for updates at start and every six hours. Reports status through `send`. */
export function startUpdater(send: (s: UpdateStatus) => void): Updater {
  const hasFeed = existsSync(join(process.resourcesPath ?? "", "app-update.yml"))
  if (!updatesEnabled(process.env, app.isPackaged, hasFeed)) return { install: () => {} }

  autoUpdater.logger = log
  autoUpdater.autoDownload = true
  autoUpdater.autoInstallOnAppQuit = true
  autoUpdater.on("checking-for-update", () => send({ state: "checking" }))
  autoUpdater.on("update-available", (i) => send({ state: "available", version: i.version }))
  autoUpdater.on("update-not-available", () => send({ state: "none" }))
  autoUpdater.on("update-downloaded", (i) => send({ state: "downloaded", version: i.version }))
  autoUpdater.on("error", (e) => send({ state: "error", message: e.message }))

  const check = () => void autoUpdater.checkForUpdates().catch((e: unknown) => log.warn("update check failed", e))
  check()
  setInterval(check, SIX_HOURS).unref()
  return { install: () => autoUpdater.quitAndInstall() }
}
