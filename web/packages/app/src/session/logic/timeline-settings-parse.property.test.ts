import fc from "fast-check";
import { describe, expect, it } from "vitest";
import {
  BACKGROUND_ACTIVITY,
  CATEGORIES,
  DEFAULT_SETTINGS,
  DETAILS,
  DETAIL_CATEGORIES,
  PLACEMENTS,
  TIMELINE_WIDTHS,
  parseSettings,
  type TimelineSettings,
} from "./timeline-settings";

const MISSING = Symbol("missing");
type Field = { value: unknown } | typeof MISSING;

const KNOWN_TOP = new Set(["detail", "showTurnDiffs", "backgroundActivity", "timelineWidth"]);
const KNOWN_ENTRY = new Set(["placement", "details"]);

// A field slot: missing, a valid value, or an invalid value of any JSON type.
function field(valid: fc.Arbitrary<unknown>, isValid: (v: unknown) => boolean): fc.Arbitrary<Field> {
  const invalid = fc.jsonValue().filter((v) => !isValid(v));
  return fc.oneof(
    fc.constant(MISSING),
    valid.map((value) => ({ value })),
    invalid.map((value) => ({ value })),
  );
}
const inSet = (allowed: readonly string[]) => (v: unknown) => typeof v === "string" && allowed.includes(v);
const placementField = field(fc.constantFrom(...PLACEMENTS), inSet(PLACEMENTS));
const detailsField = field(fc.constantFrom(...DETAILS), inSet(DETAILS));
const turnDiffsField = field(fc.boolean(), (v) => typeof v === "boolean");
const bgField = field(fc.constantFrom(...BACKGROUND_ACTIVITY), inSet(BACKGROUND_ACTIVITY));
const widthField = field(fc.constantFrom(...TIMELINE_WIDTHS), inSet(TIMELINE_WIDTHS));

// Unknown extra keys; "__proto__" is excluded so plain assignment stays an own property.
const extras = (known: Set<string>) =>
  fc.dictionary(
    fc.string({ maxLength: 8 }).filter((k) => !known.has(k) && k !== "__proto__"),
    fc.jsonValue({ maxDepth: 2 }),
    { maxKeys: 3 },
  );

// Each category entry: a non-object, missing, or an object of field slots plus extras.
const entry = (withDetails: boolean) =>
  fc.oneof(
    { weight: 1, arbitrary: fc.constant(MISSING) },
    { weight: 1, arbitrary: fc.oneof(fc.constant(null), fc.integer(), fc.string(), fc.array(fc.integer())).map((value) => ({ value })) },
    {
      weight: 6,
      arbitrary: fc.record({
        placement: placementField,
        details: withDetails ? detailsField : fc.constant<Field>(MISSING),
        extra: extras(KNOWN_ENTRY),
      }),
    },
  );

const detailArb = fc.oneof(
  { weight: 1, arbitrary: fc.constant(MISSING) },
  { weight: 1, arbitrary: fc.oneof(fc.constant(null), fc.boolean(), fc.string(), fc.array(fc.string())).map((value) => ({ value })) },
  {
    weight: 6,
    arbitrary: fc.record({
      entries: fc.record(
        Object.fromEntries(CATEGORIES.map((c) => [c, entry((DETAIL_CATEGORIES as readonly string[]).includes(c))])) as Record<
          (typeof CATEGORIES)[number],
          ReturnType<typeof entry>
        >,
      ),
      extra: extras(new Set(CATEGORIES)),
    }),
  },
);

const settingsObject = fc.record({
  detail: detailArb,
  showTurnDiffs: turnDiffsField,
  backgroundActivity: bgField,
  timelineWidth: widthField,
  extra: extras(KNOWN_TOP),
});
type Input = typeof settingsObject extends fc.Arbitrary<infer T> ? T : never;

function isWrapped(f: unknown): f is { value: unknown } {
  return typeof f === "object" && f !== null && "value" in f && Object.keys(f).length === 1;
}
function put(target: Record<string, unknown>, key: string, f: Field) {
  if (f !== MISSING) target[key] = f.value;
}
const validIn = (allowed: readonly string[], f: Field, fallback: string) =>
  f !== MISSING && inSet(allowed)(f.value) ? f.value : fallback;

// Build the JSON object and the expected parse result side by side.
function build(input: Input): { json: Record<string, unknown>; expected: TimelineSettings } {
  const json: Record<string, unknown> = { ...input.extra };
  const expected = structuredClone(DEFAULT_SETTINGS);
  const d = input.detail;
  if (d !== MISSING) {
    if (isWrapped(d)) {
      json.detail = d.value;
    } else {
      const detail: Record<string, unknown> = { ...d.extra };
      for (const c of CATEGORIES) {
        const e = d.entries[c];
        if (e === MISSING) continue;
        if (isWrapped(e)) {
          detail[c] = e.value;
          continue;
        }
        const obj: Record<string, unknown> = { ...e.extra };
        put(obj, "placement", e.placement);
        put(obj, "details", e.details);
        detail[c] = obj;
        const exp = expected.detail[c] as { placement: string; details?: string };
        exp.placement = validIn(PLACEMENTS, e.placement, exp.placement) as string;
        if (exp.details !== undefined) exp.details = validIn(DETAILS, e.details, exp.details) as string;
      }
      json.detail = detail;
    }
  }
  put(json, "showTurnDiffs", input.showTurnDiffs);
  put(json, "backgroundActivity", input.backgroundActivity);
  put(json, "timelineWidth", input.timelineWidth);
  if (input.showTurnDiffs !== MISSING && typeof input.showTurnDiffs.value === "boolean") {
    expected.showTurnDiffs = input.showTurnDiffs.value;
  }
  expected.backgroundActivity = validIn(BACKGROUND_ACTIVITY, input.backgroundActivity, expected.backgroundActivity) as TimelineSettings["backgroundActivity"];
  expected.timelineWidth = validIn(TIMELINE_WIDTHS, input.timelineWidth, expected.timelineWidth) as TimelineSettings["timelineWidth"];
  return { json, expected };
}

function expectValid(s: TimelineSettings) {
  expect(Object.keys(s).sort()).toEqual(["backgroundActivity", "detail", "showTurnDiffs", "timelineWidth"]);
  expect(Object.keys(s.detail).sort()).toEqual([...CATEGORIES].sort());
  for (const c of CATEGORIES) {
    const e = s.detail[c] as { placement: string; details?: string };
    expect(PLACEMENTS).toContain(e.placement);
    if ((DETAIL_CATEGORIES as readonly string[]).includes(c)) {
      expect(Object.keys(e).sort()).toEqual(["details", "placement"]);
      expect(DETAILS).toContain(e.details);
    } else {
      expect(Object.keys(e)).toEqual(["placement"]);
    }
  }
  expect(typeof s.showTurnDiffs).toBe("boolean");
  expect(BACKGROUND_ACTIVITY).toContain(s.backgroundActivity);
  expect(TIMELINE_WIDTHS).toContain(s.timelineWidth);
}

describe("timeline settings parse properties", () => {
  it("Property 17: Total parse with field-level fallback (objects)", () => {
    // Feature: reasoning-timeline-parity, Property 17: Total parse with field-level fallback
    // **Validates: Requirements 8.3, 8.4, 8.10**
    fc.assert(
      fc.property(settingsObject, (input) => {
        const { json, expected } = build(input);
        const parsed = parseSettings(JSON.stringify(json));
        expectValid(parsed);
        expect(parsed).toEqual(expected);
      }),
      { numRuns: 300 },
    );
  });

  it("Property 17: Total parse with field-level fallback (non-object strings)", () => {
    // Feature: reasoning-timeline-parity, Property 17: Total parse with field-level fallback
    // **Validates: Requirements 8.3, 8.10**
    const nonObjectJson = fc
      .jsonValue()
      .filter((v) => typeof v !== "object" || v === null || Array.isArray(v))
      .map((v) => JSON.stringify(v));
    const anyString = fc.oneof(fc.constant(""), fc.string(), fc.string({ unit: "binary" }), nonObjectJson);
    fc.assert(
      fc.property(anyString, (raw) => {
        let parsed: TimelineSettings | undefined;
        expect(() => {
          parsed = parseSettings(raw);
        }).not.toThrow();
        expectValid(parsed!);
        let data: unknown;
        try {
          data = JSON.parse(raw);
        } catch {
          data = undefined;
        }
        const isObject = typeof data === "object" && data !== null && !Array.isArray(data);
        if (!isObject) expect(parsed).toEqual(DEFAULT_SETTINGS);
      }),
      { numRuns: 300 },
    );
  });
});
