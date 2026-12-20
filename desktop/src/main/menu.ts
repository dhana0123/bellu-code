import { Menu, shell, type MenuItemConstructorOptions } from "electron"

export interface MenuActions {
  newWindow: () => void
  openLogs: () => void
  isDev: boolean
}

const DOCS_URL = "https://github.com/dhana0123/bellu-code#readme"

/**
 * Standard roles only, so the OS supplies labels and shortcuts. The web app
 * handles Mod+B, Mod+Shift+B and Mod+Shift+F itself, so none of those are used here.
 */
export function buildMenu(actions: MenuActions): Menu {
  const mac = process.platform === "darwin"
  const template: MenuItemConstructorOptions[] = [
    ...(mac ? [{ role: "appMenu" as const }] : []),
    {
      label: "File",
      submenu: [
        { label: "New Window", accelerator: "CmdOrCtrl+Shift+N", click: actions.newWindow },
        { type: "separator" },
        mac ? { role: "close" } : { role: "quit" },
      ],
    },
    { role: "editMenu" },
    {
      label: "View",
      submenu: [
        { role: "reload" },
        { role: "forceReload" },
        { type: "separator" },
        { role: "resetZoom" },
        { role: "zoomIn" },
        { role: "zoomOut" },
        { type: "separator" },
        { role: "togglefullscreen" },
        ...(actions.isDev ? ([{ type: "separator" }, { role: "toggleDevTools" }] as MenuItemConstructorOptions[]) : []),
      ],
    },
    { role: "windowMenu" },
    {
      role: "help",
      submenu: [
        { label: "Documentation", click: () => void shell.openExternal(DOCS_URL) },
        { label: "Open Logs", click: actions.openLogs },
      ],
    },
  ]
  return Menu.buildFromTemplate(template)
}
