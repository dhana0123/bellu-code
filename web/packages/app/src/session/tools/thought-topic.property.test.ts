import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { thoughtTopic } from "./thought-block";

// Feature: opencode-parity-gaps, Property 15: Thought topic is one line
// **Validates: Requirements 16.1-16.4**

const ws = fc.stringMatching(/^[ \t\r\n]{0,4}$/);
const headingChars = fc.string({ maxLength: 40 }).map((s) => s.replace(/\*/g, ""));
const wsHeading = fc.array(fc.oneof(headingChars, fc.constantFrom(" ", "\n", "\t", "\r\n", "\u2028")), { maxLength: 6 }).map((a) => a.join(""));
const rest = fc.string({ maxLength: 60 });

describe("Feature: opencode-parity-gaps, Property 15: thought topic is one line", () => {
  it("never contains a line break, for any text", () => {
    fc.assert(
      fc.property(fc.oneof(fc.string(), fc.string({ unit: "binary" }), fc.tuple(ws, wsHeading, rest).map(([a, h, r]) => `${a}**${h}**${r}`)), (text) => {
        const t = thoughtTopic(text);
        if (t !== undefined) expect(t).not.toMatch(/[\r\n\u2028\u2029]/);
      }),
    );
  });

  it("is present iff text starts with a complete non-empty bold heading, equal to it with whitespace collapsed", () => {
    fc.assert(
      fc.property(ws, wsHeading, rest, (lead, heading, tail) => {
        const expected = heading.replace(/\s+/g, " ").trim();
        const t = thoughtTopic(`${lead}**${heading}**${tail}`);
        if (expected === "") expect(t).toBeUndefined();
        else expect(t).toBe(expected);
      }),
    );
  });

  it("is undefined for unclosed headings and text not starting with a heading", () => {
    fc.assert(
      fc.property(ws, headingChars, (lead, heading) => {
        expect(thoughtTopic(`${lead}**${heading}`)).toBeUndefined();
      }),
    );
    fc.assert(
      fc.property(
        fc.string({ maxLength: 40 }).filter((s) => !/^\s*\*\*/.test(s)),
        (text) => {
          expect(thoughtTopic(text)).toBeUndefined();
        },
      ),
    );
  });
});
