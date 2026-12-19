import fc from "fast-check";
import { describe, expect, test } from "vitest";
import { insertAtCaret } from "./splice";

describe("insertAtCaret", () => {
  test("examples", () => {
    expect(insertAtCaret("abcd", 1, 3, "X")).toEqual({ text: "aXd", caret: 2 });
    expect(insertAtCaret("abcd", 3, 1, "X")).toEqual({ text: "aXd", caret: 2 });
    expect(insertAtCaret("ab", -5, 99, "X")).toEqual({ text: "X", caret: 1 });
    expect(insertAtCaret("ab", 9, 9, "X")).toEqual({ text: "abX", caret: 3 });
  });
  test("separate adds spaces only next to non-whitespace", () => {
    expect(insertAtCaret("ab cd", 2, 2, "hi", { separate: true })).toEqual({ text: "ab hi cd", caret: 5 });
    expect(insertAtCaret("ab cd", 3, 3, "hi", { separate: true })).toEqual({ text: "ab hi cd", caret: 6 });
    expect(insertAtCaret("", 0, 0, "hi", { separate: true })).toEqual({ text: "hi", caret: 2 });
    expect(insertAtCaret("ab", 1, 1, "", { separate: true })).toEqual({ text: "ab", caret: 1 });
  });

  // Feature: skills-mcp-context-composer-parity, Property 51: Inserting at the caret is an exact splice
  // **Validates: Requirements 27.4, 22.5**
  test("Property 51", () => {
    fc.assert(
      fc.property(fc.string({ maxLength: 30 }), fc.nat(40), fc.string({ maxLength: 20 }), (text, c, ins) => {
        const caret = Math.min(c, text.length);
        const r = insertAtCaret(text, caret, caret, ins);
        expect(r.text).toBe(text.slice(0, caret) + ins + text.slice(caret));
        expect(r.caret).toBe(caret + ins.length);
      }),
      { numRuns: 200 },
    );
  });
  test("selection replace is a splice for any start/end", () => {
    fc.assert(
      fc.property(fc.string({ maxLength: 30 }), fc.integer({ min: -5, max: 40 }), fc.integer({ min: -5, max: 40 }), fc.string({ maxLength: 10 }), (text, s, e, ins) => {
        const a = Math.min(Math.max(Math.min(s, e), 0), text.length);
        const b = Math.min(Math.max(Math.max(s, e), 0), text.length);
        const r = insertAtCaret(text, s, e, ins);
        expect(r.text).toBe(text.slice(0, a) + ins + text.slice(b));
        expect(r.caret).toBe(a + ins.length);
      }),
      { numRuns: 200 },
    );
  });
});
