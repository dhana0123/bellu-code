import { describe, expect, test } from "bun:test"
import { deriveTerminalPalette } from "./palette"

const hex = (n: number) => `#${(n % 0x1000000).toString(16).padStart(6, "0")}`
const KEYS = [
  "background", "foreground", "cursor", "selectionBackground",
  "black", "red", "green", "yellow", "blue", "magenta", "cyan", "white",
  "brightBlack", "brightRed", "brightGreen", "brightYellow", "brightBlue", "brightMagenta", "brightCyan", "brightWhite",
] as const

describe("deriveTerminalPalette", () => {
  test("derives ANSI colours from status and interactive tokens when no ANSI tokens exist", () => {
    const p = deriveTerminalPalette({
      mode: "dark",
      background: "#101010",
      foreground: "#eeeeee",
      tokens: {
        "icon-critical-base": "#ff0000",
        "icon-success-base": "#00ff00",
        "icon-warning-base": "#ffff00",
        "icon-interactive-base": "#0000ff",
      },
    })
    expect(p.red).toBe("#ff0000")
    expect(p.green).toBe("#00ff00")
    expect(p.yellow).toBe("#ffff00")
    expect(p.blue).toBe("#0000ff")
    expect(p.background).toBe("#101010")
    expect(p.cursor).toBe("#eeeeee")
  })

  test("explicit ANSI tokens win over derived values", () => {
    const p = deriveTerminalPalette({
      mode: "light",
      background: "#ffffff",
      foreground: "#000000",
      tokens: { "ansi-red": "#aa0000", "ansi-bright-red": "#ff5555", "icon-critical-base": "#ff0000" },
    })
    expect(p.red).toBe("#aa0000")
    expect(p.brightRed).toBe("#ff5555")
  })

  test("falls back to defaults for empty tokens and invalid surface colours", () => {
    const p = deriveTerminalPalette({ mode: "dark", background: "var(--x)", foreground: "", tokens: {} })
    expect(p.background).toBe("#191515")
    for (const key of KEYS) expect(p[key]).toBeTruthy()
  })

  test("always yields all 20 colours across many token combinations", () => {
    for (let i = 1; i <= 200; i++) {
      const mode = i % 2 ? "dark" : "light"
      const p = deriveTerminalPalette({
        mode,
        background: hex(i * 7919177),
        foreground: hex(i * 104729),
        tokens: {
          "icon-critical-base": hex(i * 15485863),
          "icon-success-base": hex(i * 32452843),
          "icon-interactive-base": hex(i * 49979687),
        },
      })
      for (const key of KEYS) expect(p[key]).toMatch(/^#[0-9a-f]{6}$|^rgba?\(/i)
    }
  })
})
