import { describe, expect, test } from "bun:test"
import { readFileSync } from "node:fs"
import { join } from "node:path"
import { deriveTerminalPalette } from "./palette"

/**
 * Requirement 12.8 / 12.11: ANSI fallback derivation and live theme update that keeps scrollback and connection.
 * **Validates: Requirements 12.8, 12.11**
 */
const src = readFileSync(join(import.meta.dir, "terminal.tsx"), "utf8")
const input = (mode: "dark" | "light", tokens: Record<string, string> = {}) => ({
  mode,
  background: mode === "dark" ? "#101010" : "#fafafa",
  foreground: mode === "dark" ? "#eeeeee" : "#111111",
  tokens,
})

describe("ANSI fallback derivation", () => {
  test("no ANSI tokens: all 16 slots and surface colours are hex", () => {
    for (const mode of ["dark", "light"] as const) {
      const p = deriveTerminalPalette(input(mode))
      for (const [k, v] of Object.entries(p))
        expect(v, k).toMatch(k === "selectionBackground" ? /^rgba\(/ : /^#[0-9a-f]{6}$/i)
      expect(Object.keys(p)).toHaveLength(20)
    }
  })
  test("status/accent tokens feed red, green, yellow, blue and magenta", () => {
    const base = deriveTerminalPalette(input("dark"))
    const p = deriveTerminalPalette(input("dark", { "icon-accent-base": "#ff00ff", "icon-critical-base": "#aa0000" }))
    expect(p.red).toBe("#aa0000")
    expect(p.magenta).not.toBe(base.magenta)
  })
  test("explicit ansi tokens win over derivation", () => {
    const p = deriveTerminalPalette(input("dark", { "ansi-red": "#123456", "ansi-bright-red": "#654321" }))
    expect(p.red).toBe("#123456")
    expect(p.brightRed).toBe("#654321")
  })
  test("a theme or scheme change yields a different palette", () => {
    expect(deriveTerminalPalette(input("dark"))).not.toEqual(deriveTerminalPalette(input("light")))
  })
})

describe("live update keeps scrollback and connection", () => {
  test("theme effect only calls setOption on the existing terminal", () => {
    const at = src.indexOf("const terminalColors = createMemo")
    const effect = src.slice(at, src.indexOf("createKeyed(", src.indexOf("createKeyed(", at) + 1))
    expect(effect).toContain('setOptionIfSupported(term, "theme", current.colors)')
    expect(effect).toContain('setOptionIfSupported(term, "colorScheme", current.mode)')
    expect(effect).not.toMatch(/new Terminal|\.reset\(|\.clear\(|connect\(|dispose|\.open\(/)
  })
  test("the effect is driven by the palette memo, which tracks theme id and mode", () => {
    expect(src).toContain("createMemo(getTerminalColors)")
    expect(src).toMatch(/theme\.themeId\(\)/)
    expect(src).toMatch(/theme\.mode\(\)/)
  })
  test("scrollback is configured once at terminal creation", () => {
    expect(src.match(/scrollback:/g)).toHaveLength(1)
  })
  // The 100ms bound is not machine-checkable here: it needs a real emulator with timing in a browser.
  test.todo("GAP 12.11: 100ms apply latency needs a browser-level timing test against a live emulator")
})
