import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { type ReviewComment, formatReviewPrompt } from "./review";

const comment = fc.record({
  path: fc.constantFrom("a.ts", "b/c.ts", "d.go", "e.md"),
  side: fc.constantFrom("old" as const, "new" as const),
  line: fc.integer({ min: 1, max: 50 }),
  lineText: fc.stringMatching(/^[a-zA-Z0-9_ ]{1,12}$/),
  text: fc.stringMatching(/^[a-zA-Z0-9_]{1,12}$/),
});

describe("review properties", () => {
  it("Property 11: Review prompt formatting is grouped and ordered", () => {
    // Feature: chat-timeline-parity, Property 11: Review prompt formatting is grouped and ordered
    // Validates: Requirements 16.6
    fc.assert(
      fc.property(fc.array(comment, { minLength: 1, maxLength: 15 }), (comments: ReviewComment[]) => {
        const out = formatReviewPrompt(comments);
        const lines = out.split("\n");
        for (const c of comments) {
          expect(out).toContain(c.text);
          expect(out).toContain(`> ${c.lineText}`);
        }
        // Each path heading appears exactly once (contiguous grouping), and lines are non-decreasing under it.
        const headings = lines.map((l, i) => [l, i] as const).filter(([l]) => l.startsWith("## "));
        const paths = headings.map(([l]) => l.slice(3));
        expect(new Set(paths).size).toBe(paths.length);
        expect(new Set(paths)).toEqual(new Set(comments.map((c) => c.path)));
        headings.forEach(([, at], h) => {
          const end = h + 1 < headings.length ? headings[h + 1]![1] : lines.length;
          const nums = lines.slice(at + 1, end).flatMap((l) => {
            const m = /^Line (\d+)/.exec(l);
            return m ? [Number(m[1])] : [];
          });
          expect(nums.length).toBe(comments.filter((c) => c.path === paths[h]).length);
          expect(nums).toEqual([...nums].sort((a, b) => a - b));
        });
      }),
      { numRuns: 200 },
    );
  });
});
