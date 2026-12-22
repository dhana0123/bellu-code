/**
 * The bridge the Bellu Code desktop app (Electron) exposes as window.belluDesktop.
 * In a browser it is undefined and every caller keeps its browser behaviour.
 * Keep in sync with desktop/src/shared/bridge.ts.
 */
export type MenuStyle = "modern" | "classic";
export type WebAction = "new-session" | "open-folder" | "settings" | "home" | "back" | "forward" | "toggle-sidebar" | "search";
export type NativeAction =
  | "new-window" | "undo" | "redo" | "cut" | "copy" | "paste" | "select-all"
  | "reload" | "force-reload" | "zoom-in" | "zoom-out" | "zoom-reset" | "fullscreen" | "devtools"
  | "minimize" | "close-window" | "quit" | "docs" | "logs";

/** What the desktop updater reports. "manual" means this build cannot install it (unsigned macOS). */
export type UpdateStatus =
  | { state: "checking" }
  | { state: "available"; version: string }
  | { state: "downloaded"; version: string }
  | { state: "manual"; version: string; url: string }
  | { state: "none" }
  | { state: "disabled" }
  | { state: "error"; message: string };
export interface BelluDesktop {
  readonly platform: "darwin" | "win32" | "linux";
  readonly version: string;
  openDirectory(): Promise<string | null>;
  openExternal(url: string): Promise<void>;
  showItemInFolder(path: string): Promise<void>;
  onUpdateStatus(cb: (status: UpdateStatus) => void): () => void;
  installUpdate(): Promise<void>;
  /** Older desktop builds lack it. */
  checkUpdate?(): Promise<void>;
  onOpenProject(cb: (path: string) => void): () => void;
  runAction(action: NativeAction): Promise<void>;
  onWebAction(cb: (action: WebAction) => void): () => void;
  getMenuStyle(): Promise<MenuStyle>;
  setMenuStyle(style: MenuStyle): Promise<void>;
}

export function desktop(): BelluDesktop | undefined {
  return (globalThis as { belluDesktop?: BelluDesktop }).belluDesktop;
}
