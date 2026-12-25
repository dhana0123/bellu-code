import { describe, expect, test } from "vitest"
import { referenceDefs, splitBlocks, usesReferences } from "./md-blocks"

/** Splits and asserts the join invariant. */
function split(text: string): string[] {
  const blocks = splitBlocks(text)
  expect(blocks.join("")).toBe(text)
  return blocks
}

describe("splitBlocks edge cases", () => {
  test("empty string yields no blocks", () => {
    expect(split("")).toEqual([])
  })

  test("blank-only text keeps the join invariant", () => {
    const blocks = split("\n\n  \n")
    expect(blocks.join("")).toBe("\n\n  \n")
  })

  test("CRLF line endings are preserved and split paragraphs", () => {
    const text = "# Title\r\n\r\nPara one\r\nstill one\r\n\r\nPara two\r\n"
    const blocks = split(text)
    expect(blocks.length).toBeGreaterThanOrEqual(3)
    expect(blocks[0]).toContain("# Title")
    expect(blocks.some((b) => b.includes("Para one\r\nstill one"))).toBe(true)
  })

  test("CRLF fence stays in one block", () => {
    const text = "```ts\r\nconst a = 1\r\n\r\nconst b = 2\r\n```\r\nafter\r\n"
    const blocks = split(text)
    expect(blocks[0]).toBe("```ts\r\nconst a = 1\r\n\r\nconst b = 2\r\n```\r\n")
  })

  test("fence closing inside a list item stays in the list block", () => {
    const text = "- item\n  ```js\n  x()\n\n  y()\n  ```\n- next\n\nAfter\n"
    const blocks = split(text)
    expect(blocks).toHaveLength(2)
    expect(blocks[0]).toContain("- next")
    expect(blocks[0]).toContain("  ```\n")
    expect(blocks[1]).toBe("After\n")
  })

  test("$$ inside a fence does not open math", () => {
    const text = "```\n$$\nnot math\n```\n\nPara\n\nNext\n"
    const blocks = split(text)
    expect(blocks[0]).toBe("```\n$$\nnot math\n```\n\n")
    expect(blocks).toHaveLength(3)
  })

  test("unclosed fence tail is one block to end of input", () => {
    const text = "Intro\n\n```py\nprint(1)\n\n# not heading\n- not list\n"
    const blocks = split(text)
    expect(blocks).toHaveLength(2)
    expect(blocks[1]).toBe("```py\nprint(1)\n\n# not heading\n- not list\n")
  })

  test("unclosed fence without trailing newline", () => {
    const blocks = split("```\nabc")
    expect(blocks).toEqual(["```\nabc"])
  })

  test("longer closing fence closes, shorter does not", () => {
    const blocks = split("````\n```\nstill code\n````\nafter\n")
    expect(blocks[0]).toBe("````\n```\nstill code\n````\n")
  })
})

describe("splitBlocks structures", () => {
  test("fenced code keeps open, body, and close together", () => {
    const text = "Before\n\n```ts\nline1\n\nline2\n```\n\nAfter\n"
    const blocks = split(text)
    expect(blocks.find((b) => b.startsWith("```"))).toBe("```ts\nline1\n\nline2\n```\n\n")
  })

  test("tilde fence stays together", () => {
    const blocks = split("~~~\na\n\nb\n~~~\n")
    expect(blocks).toEqual(["~~~\na\n\nb\n~~~\n"])
  })

  test("$$ math with blank lines stays in one block", () => {
    const text = "Intro\n\n$$\na = b\n\nc = d\n$$\n\nOutro\n"
    const blocks = split(text)
    expect(blocks.find((b) => b.startsWith("$$"))).toBe("$$\na = b\n\nc = d\n$$\n\n")
  })

  test("single-line $$ math does not swallow following text", () => {
    const blocks = split("$$x$$\n\nNext\n")
    expect(blocks).toHaveLength(2)
  })

  test("loose list stays in one block", () => {
    const text = "Intro\n\n- a\n\n- b\n  - nested\n- c\n\nOutro\n"
    const blocks = split(text)
    expect(blocks).toHaveLength(3)
    expect(blocks[1]).toBe("- a\n\n- b\n  - nested\n- c\n\n")
  })

  test("ordered list stays in one block", () => {
    const blocks = split("1. one\n2. two\n3. three\n")
    expect(blocks).toEqual(["1. one\n2. two\n3. three\n"])
  })

  test("table stays in one block", () => {
    const text = "Intro\n\n| a | b |\n| - | - |\n| 1 | 2 |\n| 3 | 4 |\n\nOutro\n"
    const blocks = split(text)
    expect(blocks).toHaveLength(3)
    expect(blocks[1]).toBe("| a | b |\n| - | - |\n| 1 | 2 |\n| 3 | 4 |\n\n")
  })

  test("blockquote stays in one block", () => {
    const blocks = split("> a\n> b\nlazy\n\nOutro\n")
    expect(blocks).toEqual(["> a\n> b\nlazy\n\n", "Outro\n"])
  })

  test("headings and paragraphs separate", () => {
    const blocks = split("# H\ntext\n\nmore\n")
    expect(blocks.length).toBeGreaterThanOrEqual(3)
  })
})

describe("referenceDefs", () => {
  test("returns empty string when there are none", () => {
    expect(referenceDefs("plain text\n")).toBe("")
    expect(referenceDefs("")).toBe("")
  })

  test("finds definitions arriving after the block that uses them", () => {
    const text = "See [docs][d] here.\n\nMore.\n\n[d]: https://example.com \"Docs\"\n"
    const blocks = split(text)
    expect(usesReferences(blocks[0]!)).toBe(true)
    expect(referenceDefs(text)).toBe("[d]: https://example.com \"Docs\"")
    // The prefix alone has no definitions, so the full source is needed.
    expect(referenceDefs(blocks[0]!)).toBe("")
  })

  test("ignores definitions inside fences", () => {
    expect(referenceDefs("```\n[x]: https://a.b\n```\n[y]: https://c.d\n")).toBe("[y]: https://c.d")
  })

  test("handles CRLF", () => {
    expect(referenceDefs("[a]: https://a.b\r\n[b]: https://c.d\r\n")).toBe("[a]: https://a.b\n[b]: https://c.d")
  })
})

describe("usesReferences", () => {
  test("detects full, collapsed, and shortcut uses", () => {
    expect(usesReferences("a [x][y] b")).toBe(true)
    expect(usesReferences("a [x][] b")).toBe(true)
    expect(usesReferences("a [x] b")).toBe(true)
  })

  test("ignores inline links and plain text", () => {
    expect(usesReferences("a [x](https://a.b) b")).toBe(false)
    expect(usesReferences("no links")).toBe(false)
  })
})
