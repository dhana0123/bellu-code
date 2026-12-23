import fc from "fast-check";
import { describe, expect, it } from "vitest";
import {
  BACKGROUND_ACTIVITY,
  DETAILS,
  PLACEMENTS,
  TIMELINE_WIDTHS,
  parseSettings,
  serializeSettings,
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

describe("timeline settings round trip", () => {
  it("Property 16: Timeline settings round trip", () => {
    // Feature: reasoning-timeline-parity, Property 16: Timeline settings round trip
    // **Validates: Requirements 8.9**
    fc.assert(
      fc.property(settings, (s) => {
        expect(parseSettings(serializeSettings(s))).toEqual(s);
      }),
      { numRuns: 200 },
    );
  });
});
