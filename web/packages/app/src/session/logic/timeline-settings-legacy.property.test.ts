import fc from "fast-check";
import { describe, expect, it } from "vitest";
import {
  BACKGROUND_ACTIVITY,
  DEFAULT_SETTINGS,
  GROUPING,
  LEGACY_THINKING_KEY,
  SETTINGS_KEY,
  THINKING,
  TIMELINE_WIDTHS,
  VERBOSITY,
  fromLegacy,
  initialRead,
  migrate,
  parseSettings,
  serializeSettings,
  type MigrationStorage,
  type TimelineSettings,
} from "./timeline-settings";

const LEGACY_VALID = ["expanded", "collapsed", "hidden"] as const;
const legacyArb: fc.Arbitrary<string | null> = fc.oneof(
  fc.constant(null),
  fc.constantFrom(...LEGACY_VALID),
  fc.constantFrom(...LEGACY_VALID).map((v) => v.toUpperCase()),
  fc.constantFrom(...LEGACY_VALID).map((v) => ` ${v}`),
  fc.string(),
);
const settingsArb: fc.Arbitrary<TimelineSettings> = fc.record({
  thinking: fc.constantFrom(...THINKING),
  grouping: fc.constantFrom(...GROUPING),
  verbosity: fc.constantFrom(...VERBOSITY),
  showTurnDiffs: fc.boolean(),
  backgroundActivity: fc.constantFrom(...BACKGROUND_ACTIVITY),
  timelineWidth: fc.constantFrom(...TIMELINE_WIDTHS),
});
const v1Present: fc.Arbitrary<string> = fc.oneof(settingsArb.map(serializeSettings), fc.string(), fc.constant(""));

function memStorage(seed: Record<string, string>) {
  const data = new Map(Object.entries(seed));
  const ls: MigrationStorage = {
    getItem: (k) => data.get(k) ?? null,
    setItem: (k, v) => void data.set(k, v),
    removeItem: (k) => void data.delete(k),
  };
  return { ls, data };
}

describe("timeline settings legacy key migration", () => {
  it("Property 4: Legacy key migration", () => {
    // Feature: timeline-opencode-layout, Property 4: Legacy key migration
    // **Validates: Requirements 2.6, 2.7, 2.8**
    fc.assert(
      fc.property(fc.option(v1Present, { nil: null }), legacyArb, (v1, legacy) => {
        const seed: Record<string, string> = {};
        if (v1 !== null) seed[SETTINGS_KEY] = v1;
        if (legacy !== null) seed[LEGACY_THINKING_KEY] = legacy;
        const { ls, data } = memStorage(seed);
        const result = migrate(ls);
        const read = initialRead(v1, legacy);
        expect(result).toEqual(read.settings);
        if (v1 !== null) {
          // 2.8: v1 present, legacy ignored and left alone.
          expect(result).toEqual(parseSettings(v1));
          expect(data.get(SETTINGS_KEY)).toBe(v1);
          expect(data.get(LEGACY_THINKING_KEY) ?? null).toBe(legacy);
        } else {
          // 2.6, 2.7: thinking from the legacy value, new shape written, legacy removed.
          const expectThinking =
            legacy === "hidden" || legacy === "collapsed" ? "hide" : legacy === "expanded" ? "show" : DEFAULT_SETTINGS.thinking;
          expect(result).toEqual({ ...DEFAULT_SETTINGS, thinking: expectThinking });
          expect(fromLegacy(legacy)).toEqual(result);
          expect(parseSettings(data.get(SETTINGS_KEY) ?? null)).toEqual(result);
          expect(data.has(LEGACY_THINKING_KEY)).toBe(false);
        }
        expect(DEFAULT_SETTINGS.thinking).toBe("hide");
      }),
      { numRuns: 300 },
    );
  });
});
