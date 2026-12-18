import { describe, expect, test } from "vitest"
import { parseAnsi, stripAnsi } from "./ansi"

describe("parseAnsi", () => {
  test("plain text is one unstyled run", () => {
    expect(parseAnsi("hello")).toEqual([{ text: "hello" }])
  })

  test("colours and attributes apply until reset", () => {
    expect(parseAnsi("\x1b[1;31mred\x1b[0m plain")).toEqual([
      { text: "red", fg: "red", bold: true },
      { text: " plain" },
    ])
  })

  test("bright foreground and background", () => {
    expect(parseAnsi("\x1b[92;104mx")).toEqual([{ text: "x", fg: "bright-green", bg: "bright-blue" }])
  })

  test("dim, italic, underline and their resets", () => {
    expect(parseAnsi("\x1b[2;3;4ma\x1b[22;23;24mb")).toEqual([
      { text: "a", dim: true, italic: true, underline: true },
      { text: "b" },
    ])
  })

  test("empty SGR resets", () => {
    expect(parseAnsi("\x1b[34ma\x1b[mb")).toEqual([{ text: "a", fg: "blue" }, { text: "b" }])
  })

  test("unsupported sequences are removed and surrounding text kept", () => {
    expect(stripAnsi("a\x1b[2Kb\x1b[10;5Hc\x1b]0;title\x07d\x1b]8;;u\x1b\\e\x1bcf")).toBe("abcdef")
  })

  test("256-colour arguments are skipped without leaking digits", () => {
    expect(parseAnsi("\x1b[38;5;200;1mx")).toEqual([{ text: "x", bold: true }])
  })

  test("truncated sequences never leave an ESC byte", () => {
    expect(stripAnsi("ok\x1b[3")).toBe("ok")
    expect(stripAnsi("ok\x1b")).toBe("ok")
  })
})
