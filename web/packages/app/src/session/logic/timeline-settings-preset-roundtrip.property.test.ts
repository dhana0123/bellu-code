import fc from "fast-check";
import { describe, expect, it } from "vitest";
import {
  BACKGROUND_ACTIVITY,
  DETAILS,
  PLACEMENTS,
  PRESETS,
  TIMELINE_WIDTHS,
  applyPreset,
  detectPreset,
  type TimelineDetail,
  type TimelineSettings,
} from "./timeline-settings";

const placement = fc.constantFrom(...PLACEMENTS);
const details = fc.constantFrom(...DETAILS);
const withDetails = fc.record({ placement, details });
const placementOnly = fc.record({ placement });

const timelineDetail: fc.Arbitrary<TimelineDetail> = fc.record({
  shell: withDetails,
  edit: withDetails,
  thinking: withDetails,
  subagents: placementOnly,
  notices: placementOnly,
  tools: placementOnly,
  commentary: placementOnly,
});

const settings: fc.Arbitrary<TimelineSettings> = fc.record({
  detail: timelineDetail,
  showTurnDiffs: fc.boolean(),
  backgroundActivity: fc.constantFrom(...BACKGROUND_ACTIVITY),
  timelineWidth: fc.constantFrom(...TIMELINE_WIDTHS),
});

const preset = fc.constantFrom(...PRESETS);

describe("timeline settings preset round trip", () => {
  it("Property 18: Preset apply and detect round trip", () => {
    // Feature: reasoning-timeline-parity, Property 18: Preset apply and detect round trip
    // Validates: Requirements 9.7, 9.11
    fc.assert(
      fc.property(settings, preset, (s, p) => {
        const before = structuredClone(s);
        const next = applyPreset(s, p.id);
        expect(next.detail).toEqual(p.value);
        expect(detectPreset(next.detail)).toBe(p.id);
        expect(next.showTurnDiffs).toBe(before.showTurnDiffs);
        expect(next.backgroundActivity).toBe(before.backgroundActivity);
        expect(next.timelineWidth).toBe(before.timelineWidth);
        // The input is not mutated and the result does not alias the preset table.
        expect(s).toEqual(before);
        expect(next.detail).not.toBe(p.value);
      }),
      { numRuns: 200 },
    );
  });
});
