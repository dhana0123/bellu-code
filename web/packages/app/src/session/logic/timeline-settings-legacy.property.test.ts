import fc from "fast-check";
import { describe, expect, it } from "vitest";
import {
  BACKGROUND_ACTIVITY,
  CATEGORIES,
  DETAILS,
  DETAIL_CATEGORIES,
  DEFAULT_SETTINGS,
  PLACEMENTS,
  TIMELINE_WIDTHS,
  fromLegacy,
  initialRead,
  parseSettings,
  serializeSettings,
  type TimelineSettings,
} from "./timeline-settings";

const LEGACY_VALID = ["expanded", "collapsed", "hidden"] as const;

// Legacy values: absent, the three exact values, near misses (case, whitespace,
// quoting, empty string), and arbitrary strings.
const nearMiss = fc
  .tuple(fc.constantFrom(...LEGACY_VALID), fc.constantFrom("upper", "title", "pad", "quote", "trail"))
  .map(([v, kind]) => {
    switch (kind) {
      case "upper":
        return v.toUpperCase();
      case "title":
        return v[0]!.toUpperCase() + v.slice(1);
      case "pad":
        return ` ${v}`;
      case "quote":
        return JSON.stringify(v);
      default:
        return `${v}\n`;
    }
  });
const legacyArb: fc.Arbitrary<string | null> = fc.oneof(
  fc.constant(null),
  fc.constant(""),
  fc.constantFrom(...LEGACY_VALID),
  nearMiss,
  fc.string(),
);

// A full, valid settings object, serialized.
const settingsArb: fc.Arbitrary<TimelineSettings> = fc
  .record({
    placements: fc.array(fc.constantFrom(...PLACEMENTS), { minLength: CATEGORIES.length, maxLength: CATEGORIES.length }),
    details: fc.array(fc.constantFrom(...DETAILS), { minLength: DETAIL_CATEGORIES.length, maxLength: DETAIL_CATEGORIES.length }),
    showTurnDiffs: fc.boolean(),
    backgroundActivity: fc.constantFrom(...BACKGROUND_ACTIVITY),
    timelineWidth: fc.constantFrom(...TIMELINE_WIDTHS),
  })
  .map((r) => {
    const s = structuredClone(DEFAULT_SETTINGS);
    CATEGORIES.forEach((c, i) => {
      s.detail[c].placement = r.placements[i]!;
    });
    DETAIL_CATEGORIES.forEach((c, i) => {
      s.detail[c].details = r.details[i]!;
    });
    return { ...s, showTurnDiffs: r.showTurnDiffs, backgroundActivity: r.backgroundActivity, timelineWidth: r.timelineWidth };
  });

// Present v1 values: valid JSON, partial/invalid JSON objects, non-JSON strings, empty string.
const v1Present: fc.Arbitrary<string> = fc.oneof(
  settingsArb.map(serializeSettings),
  fc.jsonValue({ maxDepth: 3 }).map((v) => JSON.stringify(v)),
  fc.constant(""),
  fc.string(),
);
const v1Arb: fc.Arbitrary<string | null> = fc.oneof(fc.constant(null), v1Present);

function expectedFromLegacy(legacy: string | null): TimelineSettings {
  const s = structuredClone(DEFAULT_SETTINGS);
  if (legacy === "expanded") s.detail.thinking = { placement: "separate", details: "expanded" };
  else if (legacy === "collapsed") s.detail.thinking = { placement: "separate", details: "collapsed" };
  else if (legacy === "hidden") s.detail.thinking = { placement: "hidden", details: "collapsed" };
  return s;
}

describe("timeline settings legacy migration properties", () => {
  it("Property 25: Legacy migration mapping and precedence", () => {
    // Feature: reasoning-timeline-parity, Property 25: Legacy migration mapping and precedence
    // **Validates: Requirements 11.1, 11.2, 11.3, 11.4, 11.7**
    const snapshot = structuredClone(DEFAULT_SETTINGS);
    fc.assert(
      fc.property(v1Arb, legacyArb, (v1, legacy) => {
        const result = initialRead(v1, legacy);
        if (v1 !== null) {
          // Req 11.7: a present v1 key wins, valid or not; legacy is ignored.
          expect(result.migrate).toBe(false);
          expect(result.settings).toEqual(parseSettings(v1));
          expect(initialRead(v1, null).settings).toEqual(result.settings);
        } else {
          // Req 11.1–11.4: migrate from the exact legacy value, defaults otherwise.
          expect(result.migrate).toBe(true);
          expect(result.settings).toEqual(expectedFromLegacy(legacy));
          expect(fromLegacy(legacy)).toEqual(result.settings);
        }
        // The result must not alias DEFAULT_SETTINGS, which stays unchanged.
        expect(result.settings.detail).not.toBe(DEFAULT_SETTINGS.detail);
        expect(DEFAULT_SETTINGS).toEqual(snapshot);
      }),
      { numRuns: 300 },
    );
  });
});
