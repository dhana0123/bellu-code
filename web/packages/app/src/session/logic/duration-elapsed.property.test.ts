import fc from "fast-check";
import { describe, expect, test } from "vitest";
import { elapsedLabel } from "./duration";
// Feature: reasoning-timeline-parity, Property 27: Elapsed thinking label
// **Validates: Requirements 7.6**
// Epoch-millisecond start times and elapsed spans biased toward the one-second boundary.
const startArb = fc.integer({ min: 0, max: 4_102_444_800_000 });
const elapsedArb = fc.oneof(
  fc.integer({ min: 0, max: 999 }),
  fc.integer({ min: 990, max: 1010 }),
  fc.integer({ min: 1000, max: 24 * 60 * 60 * 1000 }),
  fc.integer({ min: 0, max: 1_000_000 }).map((s) => s * 1000),
);

describe("Property 27: Elapsed thinking label", () => {
  test("is \"<1s\" below one second, else whole floored seconds", () => {
    fc.assert(
      fc.property(startArb, elapsedArb, (start, elapsed) => {
        const end = start + elapsed;
        const label = elapsedLabel(start, end);
        if (elapsed < 1000) {
          expect(label).toBe("<1s");
          return;
        }
        expect(label).toBe(`${Math.floor(elapsed / 1000)}s`);
        // Independent check: N seconds means N*1000 <= elapsed < (N+1)*1000.
        const seconds = Number(label.slice(0, -1));
        expect(Number.isInteger(seconds)).toBe(true);
        expect(seconds * 1000).toBeLessThanOrEqual(elapsed);
        expect((seconds + 1) * 1000).toBeGreaterThan(elapsed);
      }),
      { numRuns: 200 },
    );
  });
});
