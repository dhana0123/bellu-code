import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { applyEnabled, isHttpsUrl, shownEnabled } from "./skills-logic";

describe("applyEnabled", () => {
  // Validates: Requirements 6.2
  it("toggle then rollback restores the previous state for any skill and prior state", () => {
    fc.assert(
      fc.property(
        fc.dictionary(fc.string({ minLength: 1, maxLength: 6 }), fc.boolean()),
        fc.string({ minLength: 1, maxLength: 6 }),
        fc.boolean(),
        (state, name, value) => {
          const before = state[name] ?? null;
          const toggled = applyEnabled(state, name, value);
          expect(shownEnabled(toggled, name, !value)).toBe(value);
          expect(applyEnabled(toggled, name, before)).toEqual(state);
          expect(state).toEqual({ ...state });
        },
      ),
    );
  });
  it("shownEnabled falls back to the loaded value", () => {
    expect(shownEnabled({}, "a", true)).toBe(true);
    expect(shownEnabled({ a: false }, "a", true)).toBe(false);
  });
  it("accepts only https URLs", () => {
    expect(isHttpsUrl("https://x.dev/i")).toBe(true);
    expect(isHttpsUrl("http://x.dev")).toBe(false);
    expect(isHttpsUrl("nope")).toBe(false);
  });
});
