import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { compareVersions, findingCardView, lowestFixed, NO_FIX_TEXT } from "./finding-card-logic";
import type { Finding } from "./model";

const base: Finding = {
  id: "f1",
  severity: "high",
  title: "Vulnerable package",
  description: "desc",
} as unknown as Finding;

const release = fc.array(fc.nat(30), { minLength: 1, maxLength: 4 }).map((s) => s.join("."));
const pre = fc.array(fc.oneof(fc.nat(9).map(String), fc.constantFrom("alpha", "beta", "rc")), { minLength: 1, maxLength: 2 }).map((p) => p.join("."));
const version = fc.tuple(release, fc.option(pre, { nil: undefined })).map(([r, p]) => (p ? `${r}-${p}` : r));
const versions = fc.array(version, { maxLength: 8 });
const cmp = compareVersions;

describe("lowest fixed version", () => {
  // Feature: onboarding-and-vuln-sources, Property 23: Lowest fixed version above installed
  // **Validates: Requirements 13.2, 13.5**
  it("returns the minimum listed version strictly greater than installed, else undefined", () => {
    fc.assert(
      fc.property(version, versions, (installed, fixed) => {
        const got = lowestFixed(installed, fixed);
        const above = fixed.filter((v) => cmp(v, installed) > 0);
        if (above.length === 0) {
          expect(got).toBeUndefined();
          return;
        }
        expect(got).toBeDefined();
        expect(fixed).toContain(got);
        expect(cmp(got as string, installed)).toBeGreaterThan(0);
        for (const v of above) expect(cmp(got as string, v)).toBeLessThanOrEqual(0);
      }),
      { numRuns: 200 },
    );
  });

  // Feature: onboarding-and-vuln-sources, Property 23: Lowest fixed version above installed
  // **Validates: Requirements 13.2, 13.5**
  it("compareVersions is antisymmetric and transitive", () => {
    fc.assert(
      fc.property(version, version, version, (a, b, c) => {
        expect(Math.sign(cmp(a, b))).toBe(-Math.sign(cmp(b, a)));
        expect(cmp(a, a)).toBe(0);
        if (cmp(a, b) <= 0 && cmp(b, c) <= 0) expect(cmp(a, c)).toBeLessThanOrEqual(0);
      }),
      { numRuns: 300 },
    );
  });

  // Feature: onboarding-and-vuln-sources, Property 23: Lowest fixed version above installed
  // **Validates: Requirements 13.2, 13.5**
  it("card shows 'No fix available yet' with canFix=false exactly when nothing is above installed", () => {
    fc.assert(
      fc.property(version, versions, (installed, fixed) => {
        const view = findingCardView(base, { installed_version: installed, fixed_versions: fixed });
        const expected = lowestFixed(installed, fixed);
        if (expected === undefined) {
          expect(view.fix.text).toBe(NO_FIX_TEXT);
          expect(view.fix.canFix).toBe(false);
          expect(view.fix.version).toBeUndefined();
        } else {
          expect(view.fix.canFix).toBe(true);
          expect(view.fix.version).toBe(expected);
        }
      }),
      { numRuns: 200 },
    );
  });
});
