import fc from "fast-check";
import { describe, expect, it } from "vitest";
import {
  BACKGROUND_ACTIVITY,
  DEFAULT_SETTINGS,
  GROUPING,
  THINKING,
  TIMELINE_WIDTHS,
  VERBOSITY,
  parseSettings,
  type TimelineSettings,
} from "./timeline-settings";

type Field = keyof TimelineSettings;
const ALLOWED: Record<Field, readonly unknown[]> = {
  thinking: THINKING,
  grouping: GROUPING,
  verbosity: VERBOSITY,
  showTurnDiffs: [true, false],
  backgroundActivity: BACKGROUND_ACTIVITY,
  timelineWidth: TIMELINE_WIDTHS,
};
const FIELDS = Object.keys(ALLOWED) as Field[];

function assertValid(s: TimelineSettings) {
  for (const f of FIELDS) expect(ALLOWED[f]).toContain(s[f]);
  expect(Object.keys(s).sort()).toEqual([...FIELDS].sort());
}

// Per field: absent, a valid value, or a junk value (never in the allowed set).
const junk = fc.oneof(
  fc.string().filter((x) => !["hide", "show", "none", "auto", "low", "medium", "high", "off", "left", "center", "right", "focused", "comfortable", "wide"].includes(x)),
  fc.integer(),
  fc.constant(null),
  fc.array(fc.string(), { maxLength: 2 }),
  fc.dictionary(fc.string(), fc.string(), { maxKeys: 2 }),
);
const fieldValue = (f: Field) =>
  fc.oneof(
    fc.constant(undefined),
    fc.constantFrom(...ALLOWED[f]),
    f === "showTurnDiffs" ? junk.filter((x) => typeof x !== "boolean") : junk,
  );
const objectArb = fc
  .tuple(...FIELDS.map(fieldValue))
  .map((vals) => Object.fromEntries(FIELDS.flatMap((f, i) => (vals[i] === undefined ? [] : [[f, vals[i]]]))));

describe("timeline settings parsing", () => {
  it("Property 2: Parsing is total with per-field fallback (any string or null)", () => {
    // Feature: timeline-opencode-layout, Property 2: Parsing is total with per-field fallback
    // **Validates: Requirements 2.1**
    fc.assert(
      fc.property(fc.oneof(fc.constant(null), fc.string(), fc.jsonValue().map((v) => JSON.stringify(v))), (raw) => {
        assertValid(parseSettings(raw));
      }),
      { numRuns: 300 },
    );
  });

  it("Property 2: valid fields are kept and others fall back to the default", () => {
    // Feature: timeline-opencode-layout, Property 2: Parsing is total with per-field fallback
    // **Validates: Requirements 2.2**
    fc.assert(
      fc.property(objectArb, (obj) => {
        const out = parseSettings(JSON.stringify(obj));
        assertValid(out);
        for (const f of FIELDS) {
          const v = (obj as Record<string, unknown>)[f];
          const ok = ALLOWED[f].includes(v);
          expect(out[f]).toBe(ok ? v : DEFAULT_SETTINGS[f]);
        }
      }),
      { numRuns: 300 },
    );
  });

  it("returns defaults for null, empty, invalid JSON and non-objects", () => {
    for (const raw of [null, "", "{", "null", "[]", "42", '"x"']) expect(parseSettings(raw)).toEqual(DEFAULT_SETTINGS);
  });
});
