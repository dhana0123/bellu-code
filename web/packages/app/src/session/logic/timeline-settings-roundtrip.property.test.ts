import fc from "fast-check";
import { describe, expect, it } from "vitest";
import {
  BACKGROUND_ACTIVITY,
  GROUPING,
  THINKING,
  TIMELINE_WIDTHS,
  VERBOSITY,
  parseSettings,
  serializeSettings,
  type TimelineSettings,
} from "./timeline-settings";

const settings: fc.Arbitrary<TimelineSettings> = fc.record({
  thinking: fc.constantFrom(...THINKING),
  grouping: fc.constantFrom(...GROUPING),
  verbosity: fc.constantFrom(...VERBOSITY),
  showTurnDiffs: fc.boolean(),
  backgroundActivity: fc.constantFrom(...BACKGROUND_ACTIVITY),
  timelineWidth: fc.constantFrom(...TIMELINE_WIDTHS),
});

describe("timeline settings round trip", () => {
  it("Property 1: Settings round trip", () => {
    // Feature: timeline-opencode-layout, Property 1: Settings round trip
    // **Validates: Requirements 1.4**
    fc.assert(
      fc.property(settings, (s) => {
        expect(parseSettings(serializeSettings(s))).toEqual(s);
      }),
      { numRuns: 200 },
    );
  });
});
