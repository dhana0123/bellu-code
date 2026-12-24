import fc from "fast-check";
import { describe, expect, it } from "vitest";
import {
  BACKGROUND_ACTIVITY,
  DEFAULT_SETTINGS,
  TIMELINE_WIDTHS,
  parseSettings,
} from "./timeline-settings";

const placement = fc.oneof(
  fc.constantFrom("hidden", "separate", "grouped"),
  fc.string(),
  fc.constant(undefined),
);
const details = fc.oneof(fc.constantFrom("collapsed", "expanded"), fc.string(), fc.constant(undefined));
const maybe = <T>(a: fc.Arbitrary<T>) => fc.oneof(a, fc.string(), fc.constant(undefined));

// Old_Settings: has a `detail` key, no new-shape thinking/grouping/verbosity.
const oldArb = fc.record(
  {
    detail: fc.oneof(
      fc.record(
        { thinking: fc.record({ placement, details }, { requiredKeys: [] }), shell: fc.anything() },
        { requiredKeys: [] },
      ),
      // JSON.stringify drops undefined, which would remove the `detail` key.
      fc.anything().filter((v) => v !== undefined),
    ),
    showTurnDiffs: maybe(fc.boolean()),
    backgroundActivity: maybe(fc.constantFrom(...BACKGROUND_ACTIVITY)),
    timelineWidth: maybe(fc.constantFrom(...TIMELINE_WIDTHS)),
  },
  { requiredKeys: ["detail"] },
);

describe("timeline settings old-shape migration", () => {
  it("Property 3: Old-shape migration", () => {
    // Feature: timeline-opencode-layout, Property 3: Old-shape migration
    // **Validates: Requirements 2.3, 2.4, 2.5**
    fc.assert(
      fc.property(oldArb, (old) => {
        const out = parseSettings(JSON.stringify(old));
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const d = old.detail as any;
        const t = d && typeof d === "object" && !Array.isArray(d) ? d.thinking : undefined;
        const hidden =
          t && typeof t === "object" && !Array.isArray(t) && (t.placement === "hidden" || t.details === "collapsed");
        expect(out.thinking).toBe(hidden ? "hide" : "show");
        expect(out.grouping).toBe("auto");
        expect(out.verbosity).toBe("low");
        expect(out.showTurnDiffs).toBe(typeof old.showTurnDiffs === "boolean" ? old.showTurnDiffs : DEFAULT_SETTINGS.showTurnDiffs);
        expect(out.backgroundActivity).toBe(
          (BACKGROUND_ACTIVITY as readonly unknown[]).includes(old.backgroundActivity)
            ? old.backgroundActivity
            : DEFAULT_SETTINGS.backgroundActivity,
        );
        expect(out.timelineWidth).toBe(
          (TIMELINE_WIDTHS as readonly unknown[]).includes(old.timelineWidth)
            ? old.timelineWidth
            : DEFAULT_SETTINGS.timelineWidth,
        );
        expect(out).not.toHaveProperty("detail");
      }),
      { numRuns: 300 },
    );
  });
});
