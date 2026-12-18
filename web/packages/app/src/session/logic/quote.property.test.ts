import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { QUOTE_LIMIT, composePrompt, truncateQuote } from "./quote";

describe("quote properties", () => {
  it("Property 8: Quote truncation and composition", () => {
    // Feature: chat-timeline-parity, Property 8: Quote truncation and composition
    // Validates: Requirements 13.6, 13.11
    const long = fc.string({ minLength: QUOTE_LIMIT - 5, maxLength: QUOTE_LIMIT + 50 });
    const text = fc.oneof(fc.string({ maxLength: 60 }), fc.string({ unit: "grapheme-ascii", maxLength: 40 }).map((s) => s.replace(/ /g, "\n")), long);
    fc.assert(
      fc.property(fc.array(text, { maxLength: 5 }), fc.string({ maxLength: 40 }), text, (quotes, typed, one) => {
        expect(truncateQuote(one).length).toBeLessThanOrEqual(QUOTE_LIMIT + 1);
        const out = composePrompt(quotes, typed);
        expect(out.endsWith(typed)).toBe(true);
        const head = out.slice(0, out.length - typed.length);
        for (const q of quotes) {
          if (q.trim() === "") continue;
          for (const line of truncateQuote(q).split("\n")) expect(head).toContain(`> ${line}`);
        }
        for (const line of head.split("\n")) expect(line === "" || line.startsWith("> ")).toBe(true);
      }),
      { numRuns: 100 },
    );
  });
});
