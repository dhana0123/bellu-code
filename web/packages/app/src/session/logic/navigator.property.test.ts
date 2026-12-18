import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { type NavMark, sampleMarks } from "./navigator";

describe("navigator properties", () => {
  it("Property 10: Navigator sampling always includes first, last and current", () => {
    // Feature: chat-timeline-parity, Property 10: Navigator sampling always includes first, last and current
    // Validates: Requirements 14.11
    // max >= 3 so first, last and current can all fit within the cap.
    fc.assert(
      fc.property(fc.integer({ min: 0, max: 200 }), fc.integer({ min: 3, max: 40 }), fc.nat(250), fc.boolean(), (n, max, curIdx, useCur) => {
        const marks: NavMark[] = Array.from({ length: n }, (_, i) => ({ messageId: `m${i}`, prompt: "", changedFiles: [] }));
        const current = useCur ? `m${curIdx}` : null; // may be absent from the list
        const out = sampleMarks(marks, current, max);
        expect(out.length).toBeLessThanOrEqual(max);
        if (n === 0) {
          expect(out).toEqual([]);
          return;
        }
        expect(out[0]).toBe(marks[0]);
        expect(out[out.length - 1]).toBe(marks[n - 1]);
        if (current !== null && curIdx < n) expect(out.map((m) => m.messageId)).toContain(current);
        const idx = out.map((m) => Number(m.messageId.slice(1)));
        expect(idx).toEqual([...new Set(idx)].sort((a, b) => a - b));
      }),
      { numRuns: 300 },
    );
  });
});
