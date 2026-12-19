import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { composePrompt } from "../../session/logic/quote";
import { clampComment, commentPreview, composeQuotes } from "./comments";

describe("comments", () => {
  it("empty comments match composePrompt", () => {
    expect(composeQuotes([{ text: "a\nb", comment: "" }, { text: "c", comment: "" }], "hi")).toBe(composePrompt(["a\nb", "c"], "hi"));
  });
  it("writes comment after its quote", () => {
    expect(composeQuotes([{ text: "a", comment: "fix" }], "t")).toBe("> a\n\nfix\n\nt");
  });
  it("clamps and previews", () => {
    expect(clampComment("x".repeat(600))).toHaveLength(500);
    expect(commentPreview("x".repeat(80))).toBe("x".repeat(80));
    const p = commentPreview("y".repeat(81));
    expect(p).toHaveLength(80);
    expect(p.endsWith("…")).toBe(true);
  });

  it("Property 32: Quote and comment composition preserves order and content", () => {
    // Feature: skills-mcp-context-composer-parity, Property 32: Quote and comment composition preserves order and content
    // Validates: Requirements 19.2, 19.4
    const word = fc.stringMatching(/^[a-z0-9]{1,12}$/);
    const pair = fc.record({ text: word, comment: fc.oneof(fc.constant(""), word.map((w) => `C${w}`)) });
    fc.assert(
      fc.property(fc.array(pair, { maxLength: 6 }), fc.string({ maxLength: 20 }), (quotes, typed) => {
        const out = composeQuotes(quotes, typed);
        expect(out.endsWith(typed)).toBe(true);
        let pos = 0;
        for (const q of quotes) {
          const needle = `> ${q.text}\n\n${q.comment === "" ? "" : `${q.comment}\n\n`}`;
          const at = out.indexOf(needle, pos);
          expect(at).toBeGreaterThanOrEqual(pos);
          pos = at + needle.length;
        }
      }),
      { numRuns: 200 },
    );
    fc.assert(
      fc.property(fc.string({ maxLength: 300 }), (c) => {
        const p = commentPreview(c);
        expect(p.length).toBeLessThanOrEqual(80);
        if (c.length <= 80) expect(p).toBe(c);
        else {
          expect(p.endsWith("…")).toBe(true);
          expect(c.startsWith(p.slice(0, -1))).toBe(true);
        }
        expect(clampComment(c).length).toBeLessThanOrEqual(500);
      }),
      { numRuns: 200 },
    );
  });
});
