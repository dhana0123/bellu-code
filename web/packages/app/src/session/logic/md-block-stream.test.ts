import fc from "fast-check"
import { describe, expect, test } from "vitest"
import { createBlockStream } from "./md-block-stream"
import { splitBlocks } from "./md-blocks"

/** Feeds the prefixes ending at each cut and returns the final blocks. */
function feed(text: string, cuts: number[]): string[] {
  const s = createBlockStream()
  let last: readonly string[] = []
  for (const c of [...cuts, text.length]) last = s.update(text.slice(0, c))
  return [...last]
}

describe("createBlockStream", () => {
  test("empty text yields no blocks", () => {
    const s = createBlockStream()
    expect(s.update("")).toEqual([])
    expect(s.settled()).toBe(0)
  })

  test("append keeps settled block strings", () => {
    const s = createBlockStream()
    const a = "one\n\ntwo\n\nthree\n\nfour"
    const before = [...s.update(a)]
    const n = s.settled()
    expect(n).toBeGreaterThan(0)
    const after = s.update(a + " more\n\nfive")
    for (let i = 0; i < n; i++) expect(after[i]).toBe(before[i])
    expect([...after]).toEqual(splitBlocks(a + " more\n\nfive"))
  })

  test("non-append resets", () => {
    const s = createBlockStream()
    s.update("alpha\n\nbeta\n\ngamma")
    const next = "different\n\ntext"
    expect([...s.update(next)]).toEqual(splitBlocks(next))
    s.update("x\n\ny\n\nz")
    s.reset()
    expect(s.settled()).toBe(0)
    expect([...s.update("q")]).toEqual(["q"])
  })

  test("join invariant at every prefix", () => {
    const text = "# T\n\npara\nmore\n\n- a\n- b\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n> q\n\n```js\nx\n```\n\nend"
    const s = createBlockStream()
    for (let i = 0; i <= text.length; i++) expect(s.update(text.slice(0, i)).join("")).toBe(text.slice(0, i))
  })

  test.each([
    ["list", "- a\n\n- b\n\n  cont\n\n- c\n\nafter"],
    ["table", "intro\n\n| a | b |\n|---|---|\n| 1 | 2 |\n| 3 | 4 |\n\nafter"],
    ["quote", "> one\n> two\n\n> three\n\nafter"],
    ["partial heading", "para\n#x\n\nnext"],
    ["fence in tail", "para\n```js\ncode\n\nmore\n```\n\nafter"],
    ["math", "a\n$$\nx\n\ny\n$$\n\nz"],
  ])("%s equals full split at every single cut", (_n, text) => {
    for (let i = 0; i <= text.length; i++) expect(feed(text, [i])).toEqual(splitBlocks(text))
  })

  test("any append split equals full split (property)", () => {
    const piece = fc.constantFrom(
      "word ", "text\n", "\n", "\n\n", "- ", "1. ", "  ", "> ", "# ", "#", "---\n", "| a | b |\n", "|---|---|\n",
      "```", "```js\n", "~~~\n", "$$\n", "`", "[x]: u\n", "\r\n",
    )
    fc.assert(
      fc.property(fc.array(piece, { maxLength: 40 }), fc.array(fc.nat(400), { maxLength: 8 }), (pieces, raw) => {
        const text = pieces.join("")
        const cuts = raw.map((c) => (text.length ? c % (text.length + 1) : 0)).sort((a, b) => a - b)
        expect(feed(text, cuts)).toEqual(splitBlocks(text))
      }),
      { numRuns: 500 },
    )
  })

  test("settled blocks are stable across an append (property)", () => {
    const piece = fc.constantFrom("word ", "text\n", "\n", "\n\n", "- ", "> ", "# ", "|a|b|\n", "|-|-|\n", "```\n", "$$\n")
    fc.assert(
      fc.property(fc.array(piece, { maxLength: 30 }), fc.array(piece, { maxLength: 10 }), (a, b) => {
        const s = createBlockStream()
        const first = [...s.update(a.join(""))]
        const n = s.settled()
        const second = s.update(a.join("") + b.join(""))
        for (let i = 0; i < n; i++) expect(second[i]).toBe(first[i])
      }),
      { numRuns: 300 },
    )
  })
})
