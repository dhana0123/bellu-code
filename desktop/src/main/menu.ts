import { Menu, type MenuItemConstructorOptions } from "electron"
import type { MenuStyle, NativeAction, WebAction } from "../shared/bridge.ts"

export interface MenuActions {
  /** Runs a menu item that the main process owns. */
  run: (action: NativeAction) => void
  /** Asks the page of the focused window to run a menu item. */
  web: (action: WebAction) => void
  style: MenuStyle
  setStyle: (style: MenuStyle) => void
  isDev: boolean
}

/**
 * The classic menu bar. It carries the same items as the page's menu. The web app handles
 * Mod+B, Mod+Shift+B and Mod+Shift+F itself, so none of those are used as accelerators here.
 */
export function buildMenu(a: MenuActions): Menu {
  const mac = process.platform === "darwin"
  const native = (label: string, action: NativeAction, accelerator?: string): MenuItemConstructorOptions => ({
    label,
    accelerator,
    click: () => a.run(action),
  })
  const web = (label: string, action: WebAction, accelerator?: string): MenuItemConstructorOptions => ({
    label,
    accelerator,
    click: () => a.web(action),
  })
  const template: MenuItemConstructorOptions[] = [
    ...(mac ? [{ role: "appMenu" as const }] : []),
    {
      label: "File",
      submenu: [
        web("New Session", "new-session"),
        native("New Window", "new-window", "CmdOrCtrl+Shift+N"),
        { type: "separator" },
        web("Open Folder…", "open-folder", "CmdOrCtrl+O"),
        { type: "separator" },
        web("Settings…", "settings", "CmdOrCtrl+,"),
        { type: "separator" },
        mac ? native("Close Window", "close-window", "CmdOrCtrl+W") : native("Quit", "quit", "CmdOrCtrl+Q"),
      ],
    },
    { role: "editMenu" },
    {
      label: "View",
      submenu: [
        web("Toggle Sidebar", "toggle-sidebar"),
        { type: "separator" },
        { role: "reload" },
        { role: "forceReload" },
        { type: "separator" },
        { role: "resetZoom" },
        { role: "zoomIn" },
        { role: "zoomOut" },
        { type: "separator" },
        { role: "togglefullscreen" },
        ...(a.isDev ? ([{ type: "separator" }, { role: "toggleDevTools" }] as MenuItemConstructorOptions[]) : []),
        ...(mac
          ? []
          : ([
              { type: "separator" },
              { label: "Classic Menu Bar", type: "checkbox", checked: a.style === "classic", click: () => a.setStyle(a.style === "classic" ? "modern" : "classic") },
            ] as MenuItemConstructorOptions[])),
      ],
    },
    {
      label: "Go",
      submenu: [web("Projects", "home"), web("Back", "back", "Alt+Left"), web("Forward", "forward", "Alt+Right"), { type: "separator" }, web("Search", "search")],
    },
    { role: "windowMenu" },
    {
      role: "help",
      submenu: [native("Documentation", "docs"), native("Open Logs", "logs")],
    },
  ]
  return Menu.buildFromTemplate(template)
}
