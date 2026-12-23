import type { NativeAction, WebAction } from "../../desktop";
import type { ActionItem } from "./logic";

/** Keys of a shortcut for the platform: Mod is ⌘ on macOS and Ctrl elsewhere. */
export function shortcutKeys(keys: readonly string[], mac: boolean): string[] {
  return keys.map((k) => (k === "Mod" ? (mac ? "⌘" : "Ctrl") : k === "Alt" && mac ? "⌥" : k));
}

/** The shell commands the Search modal offers. Desktop-only ones need the native bridge. */
export function searchActions(deps: {
  run: (action: WebAction) => void;
  navigate: (path: string) => void;
  native?: (action: NativeAction) => void;
  mac: boolean;
}): ActionItem[] {
  const { run, navigate, native, mac } = deps;
  const item = (id: string, label: string, keywords: string[], go: () => void, shortcut?: string[]): ActionItem => ({
    kind: "action",
    id,
    label,
    keywords,
    run: go,
    ...(shortcut ? { shortcut: shortcutKeys(shortcut, mac) } : {}),
  });
  const list = [
    item("new-session", "New Session", ["new", "chat", "start"], () => run("new-session")),
    item("projects", "Projects", ["home", "repositories"], () => run("home"), ["Mod", "B"]),
    item("back", "Go Back", ["previous", "history"], () => run("back"), ["Alt", "←"]),
    item("forward", "Go Forward", ["next", "history"], () => run("forward"), ["Alt", "→"]),
    item("sidebar", "Toggle Sidebar", ["panel", "hide", "show"], () => run("toggle-sidebar"), ["Mod", "Shift", "B"]),
    item("findings", "Findings", ["security", "vulnerabilities"], () => navigate("/security/findings")),
    item("scanners", "Scanners", ["scan", "security"], () => navigate("/security/scanners")),
    item("bom", "BOM", ["sbom", "dependencies", "packages"], () => navigate("/security/bom")),
    item("customize", "Customize", ["skills", "agents", "rules", "mcp"], () => navigate("/customize")),
    item("settings", "Settings", ["preferences", "providers"], () => run("settings"), ["Mod", ","]),
  ];
  if (native) {
    list.push(
      item("open-folder", "Open Folder…", ["add", "project", "directory"], () => run("open-folder"), ["Mod", "O"]),
      item("new-window", "New Window", ["window"], () => native("new-window"), ["Mod", "Shift", "N"]),
    );
  }
  return list;
}
