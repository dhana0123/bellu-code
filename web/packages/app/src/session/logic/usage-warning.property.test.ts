import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { initialUsageWarning, reduceUsageWarning, type UsageWarningEvent } from "./usage-warning";

const event: fc.Arbitrary<UsageWarningEvent> = fc.oneof(
  fc.record({ type: fc.constant("usage" as const), used: fc.integer({ min: 0, max: 200 }), limit: fc.integer({ min: 0, max: 100 }) }),
  fc.constant({ type: "dismiss" as const }),
  fc.constant({ type: "compacted" as const }),
);

describe("usage warning properties", () => {
  it("Property 29: The usage warning is a deterministic function of the usage history", () => {
    // Feature: skills-mcp-context-composer-parity, Property 29: The usage warning is a deterministic function of the usage history
    // Validates: Requirements 17.2, 17.3, 17.4, 17.5
    fc.assert(
      fc.property(fc.array(event, { maxLength: 40 }), (events) => {
        let state = initialUsageWarning;
        let lastRise = -1; // index of the latest usage event that crossed up through 80%
        let lastAction = -1; // index of the latest dismiss/compact
        let wasHigh = false;
        events.forEach((e, i) => {
          state = reduceUsageWarning(state, e);
          if (e.type === "usage") {
            const isHigh = e.limit > 0 && e.used / e.limit >= 0.8;
            if (isHigh && !wasHigh) lastRise = i;
            wasHigh = isHigh;
            const expected = isHigh && !(lastAction >= lastRise && lastAction >= 0);
            expect(state.visible).toBe(expected);
          } else {
            // an action only counts while the warning applies (ratio high)
            if (wasHigh) lastAction = i;
            expect(state.visible).toBe(false);
          }
        });
      }),
      { numRuns: 200 },
    );
  });
});
