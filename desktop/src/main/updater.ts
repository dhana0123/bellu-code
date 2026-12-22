import { existsSync, readFileSync } from "node:fs"
import { join } from "node:path"
import { app } from "electron"
import { autoUpdater } from "electron-updater"
import type { UpdateStatus } from "../shared/bridge.ts"
import { log } from "./logging.ts"
import { releasePage, updateMode, updatesEnabled } from "./updater-policy.ts"
const SIX_HOURS = 6 * 60 * 60 * 1000
export interface Updater {
  install(): void
  /** Checks now. The result arrives through `send`, errors included. */
  check(): void
}
/**
 * Checks for updates at start and every six hours. Reports status through `send`.
 * Windows, Linux and signed Mac builds download and install; unsigned Mac builds report a
 * "manual" update with the release page instead.
 */
export function startUpdater(send: (s: UpdateStatus) => void): Updater {
  const hasFeed = existsSync(join(process.resourcesPath ?? "", "app-update.yml"))
  if (!updatesEnabled(process.env, app.isPackaged, hasFeed)) {
    return { install: () => {}, check: () => send({ state: "disabled" }) }
  }
  const mode = updateMode(process.platform, appMetadata().belluMacSigned)
  autoUpdater.logger = log
  autoUpdater.autoDownload = mode === "auto"
  autoUpdater.autoInstallOnAppQuit = mode === "auto"
  autoUpdater.on("checking-for-update", () => send({ state: "checking" }))
  autoUpdater.on("update-available", (i) =>
    send(mode === "auto" ? { state: "available", version: i.version } : { state: "manual", version: i.version, url: releasePage(i.version) }),
  )
  autoUpdater.on("update-not-available", () => send({ state: "none" }))
  autoUpdater.on("update-downloaded", (i) => send({ state: "downloaded", version: i.version }))
  autoUpdater.on("error", (e) => send({ state: "error", message: e.message }))
  const check = () => void autoUpdater.checkForUpdates().catch((e: unknown) => log.warn("update check failed", e))
  check()
  setInterval(check, SIX_HOURS).unref()
  return { install: () => autoUpdater.quitAndInstall(), check }
}
/** The packaged package.json, which carries build flags from electron-builder's extraMetadata. */
function appMetadata(): Record<string, unknown> {
  try {
    return JSON.parse(readFileSync(join(app.getAppPath(), "package.json"), "utf8")) as Record<string, unknown>
  } catch {
    return {}
  }
}
