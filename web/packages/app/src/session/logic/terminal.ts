const ANSI = [
  "black", "red", "green", "yellow", "blue", "magenta", "cyan", "white",
  "brightBlack", "brightRed", "brightGreen", "brightYellow", "brightBlue", "brightMagenta", "brightCyan", "brightWhite",
] as const;
const cssName = (key: string) => `--ansi-${key.replace(/[A-Z]/g, (c) => `-${c.toLowerCase()}`)}`;

/**
 * xterm colours from the theme tokens, read through `read` (a CSS custom property lookup). A token that is not set is
 * left out, so xterm keeps its own default for it.
 */
export function terminalTheme(read: (name: string) => string): Record<string, string> {
  const out: Record<string, string> = {};
  const put = (key: string, name: string) => {
    const v = read(name).trim();
    if (v) out[key] = v;
  };
  put("background", "--color-background");
  put("foreground", "--color-foreground");
  put("cursor", "--color-foreground");
  put("selectionBackground", "--color-selected");
  for (const key of ANSI) put(key, cssName(key));
  return out;
}
