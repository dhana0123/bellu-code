/** Types and channel names shared by the main process and the preload script. */

export type UpdateStatus =
  | { state: "checking" }
  | { state: "available"; version: string }
  | { state: "downloaded"; version: string }
  | { state: "none" }
  | { state: "error"; message: string }

export interface BelluDesktop {
  readonly platform: "darwin" | "win32" | "linux"
  readonly version: string
  /** Shows the native folder dialog. Resolves to the chosen path, or null when cancelled. */
  openDirectory(): Promise<string | null>
  /** Opens an http or https URL in the system browser. */
  openExternal(url: string): Promise<void>
  showItemInFolder(path: string): Promise<void>
  onUpdateStatus(cb: (status: UpdateStatus) => void): () => void
  installUpdate(): Promise<void>
  /** Called when a bellu://open?path=<dir> link is opened. */
  onOpenProject(cb: (path: string) => void): () => void
}

/** Request/response channels (ipcRenderer.invoke). */
export const Channels = {
  openDirectory: "desktop:open-directory",
  openExternal: "desktop:open-external",
  showItemInFolder: "desktop:show-item-in-folder",
  installUpdate: "desktop:install-update",
  /** Synchronous, read once by the preload at start. */
  getInfo: "desktop:get-info",
} as const

/** Messages the main process sends to the page. */
export const Events = {
  updateStatus: "desktop:update-status",
  openProject: "desktop:open-project",
} as const
