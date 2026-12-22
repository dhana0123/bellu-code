/** Types and channel names shared by the main process and the preload script. */

export type UpdateStatus =
  | { state: "checking" }
  | { state: "available"; version: string }
  | { state: "downloaded"; version: string }
  /** A newer version exists but this build cannot install it (unsigned macOS): download it from `url`. */
  | { state: "manual"; version: string; url: string }
  | { state: "none" }
  /** This build does not check for updates (development run, no feed, or turned off). */
  | { state: "disabled" }
  | { state: "error"; message: string }

/** How the app menu is shown: a hamburger in the page header, or the native menu bar. */
export type MenuStyle = "modern" | "classic"

/** Menu items the page carries out itself (navigation and dialogs). */
export type WebAction = "new-session" | "open-folder" | "settings" | "home" | "back" | "forward" | "toggle-sidebar" | "search"

/** Menu items the main process carries out on the window that asked. */
export type NativeAction =
  | "new-window"
  | "undo"
  | "redo"
  | "cut"
  | "copy"
  | "paste"
  | "select-all"
  | "reload"
  | "force-reload"
  | "zoom-in"
  | "zoom-out"
  | "zoom-reset"
  | "fullscreen"
  | "devtools"
  | "minimize"
  | "close-window"
  | "quit"
  | "docs"
  | "logs"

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
  /** Checks for an update now; the outcome arrives through onUpdateStatus. */
  checkUpdate(): Promise<void>
  /** Called when a bellu://open?path=<dir> link is opened. */
  onOpenProject(cb: (path: string) => void): () => void
  /** Runs a menu item that the main process owns (reload, zoom, quit, ...). */
  runAction(action: NativeAction): Promise<void>
  /** Called when the native menu bar picks an item that the page owns. */
  onWebAction(cb: (action: WebAction) => void): () => void
  getMenuStyle(): Promise<MenuStyle>
  setMenuStyle(style: MenuStyle): Promise<void>
}

/** Request/response channels (ipcRenderer.invoke). */
export const Channels = {
  openDirectory: "desktop:open-directory",
  openExternal: "desktop:open-external",
  showItemInFolder: "desktop:show-item-in-folder",
  installUpdate: "desktop:install-update",
  checkUpdate: "desktop:check-update",
  runAction: "desktop:run-action",
  getMenuStyle: "desktop:get-menu-style",
  setMenuStyle: "desktop:set-menu-style",
  /** Synchronous, read once by the preload at start. */
  getInfo: "desktop:get-info",
} as const

/** Messages the main process sends to the page. */
export const Events = {
  updateStatus: "desktop:update-status",
  openProject: "desktop:open-project",
  webAction: "desktop:web-action",
} as const
