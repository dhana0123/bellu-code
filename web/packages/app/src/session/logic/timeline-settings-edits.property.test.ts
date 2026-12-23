import fc from "fast-check";
import { describe, expect, it } from "vitest";
import {
  BACKGROUND_ACTIVITY,
  CATEGORIES,
  DETAILS,
  DETAIL_CATEGORIES,
  PLACEMENTS,
  TIMELINE_WIDTHS,
  setDetails,
  setPlacement,
  type TimelineSettings,
} from "./timeline-settings";

const placement = fc.constantFrom(...PLACEMENTS);
const details = fc.constantFrom(...DETAILS);
const withDetails = fc.record({ placement, details });
const placementOnly = fc.record({ placement });

const settings: fc.Arbitrary<TimelineSettings> = fc.record({
  detail: fc.record({
    shell: withDetails,
    edit: withDetails,
    thinking: withDetails,
    subagents: placementOnly,
    notices: placementOnly,
    tools: placementOnly,
    commentary: placementOnly,
  }),
  showTurnDiffs: fc.boolean(),
  backgroundActivity: fc.constantFrom(...BACKGROUND_ACTIVITY),
  timelineWidth: fc.constantFrom(...TIMELINE_WIDTHS),
});

describe("timeline settings edit properties", () => {
  it("Property 20: Single-field edits are isolated", () => {
    // Feature: reasoning-timeline-parity, Property 20: Single-field edits are isolated
    // **Validates: Requirements 10.4**
    fc.assert(
      fc.property(settings, fc.constantFrom(...CATEGORIES), placement, (s, c, p) => {
        const before = structuredClone(s);
        const out = setPlacement(s, c, p);
        const expected = structuredClone(s);
        expected.detail[c].placement = p;
        expect(out).toEqual(expected);
        expect(s).toEqual(before);
      }),
      { numRuns: 200 },
    );
    fc.assert(
      fc.property(settings, fc.constantFrom(...DETAIL_CATEGORIES), details, (s, c, x) => {
        const before = structuredClone(s);
        const out = setDetails(s, c, x);
        const expected = structuredClone(s);
        expected.detail[c].details = x;
        expect(out).toEqual(expected);
        expect(s).toEqual(before);
      }),
      { numRuns: 200 },
    );
  });
});
