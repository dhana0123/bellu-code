export type ShortcutAction = "home" | "sidebar" | "search";

export interface ShortcutEvent {
  key: string;
  ctrlKey: boolean;
  metaKey: boolean;
  altKey: boolean;
  shiftKey: boolean;
}

/** Maps a key event to at most one shell action. Mod is Meta on macOS and Ctrl elsewhere. */
export function matchShortcut(e: ShortcutEvent, platform: string): ShortcutAction | null {
  const mac = /mac/i.test(platform);
  const mod = mac ? e.metaKey && !e.ctrlKey : e.ctrlKey && !e.metaKey;
  if (!mod || e.altKey) return null;
  const key = e.key.toLowerCase();
  if (key === "b") return e.shiftKey ? "sidebar" : "home";
  if (key === "f" && e.shiftKey) return "search";
  if (key === "k" && !e.shiftKey) return "search";
  return null;
}
