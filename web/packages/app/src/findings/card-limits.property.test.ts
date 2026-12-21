import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { DESCRIPTION_MAX, RISK_REASON_MAX, findingCardView, truncate } from "./finding-card-logic";
import type { Finding } from "./model";

const finding = (title: string, description: string): Finding => ({
  id: "f1",
  ruleId: "r1",
  title,
  description,
  category: "vuln",
  type: "dependency",
  severity: "high",
  status: "open",
  assetId: "a1",
  source: "bellu",
  firstSeen: "2024-01-01T00:00:00Z",
  lastSeen: "2024-01-01T00:00:00Z",
  occurrences: 1,
  evidence: [],
});

const len = (s: string) => Array.from(s).length;
const nonBlank = fc.string({ minLength: 1 }).filter((s) => s.trim() !== "");
const maybe = <T>(a: fc.Arbitrary<T>) => fc.option(a, { nil: undefined });

describe("card text limits and details", () => {
  // Feature: onboarding-and-vuln-sources, Property 22: Card text limits and details
  // **Validates: Requirements 13.1, 13.3**
  it("limits description to 200 and risk reason to 140 characters", () => {
    fc.assert(
      fc.property(
        fc.string({ maxLength: 600 }),
        fc.string({ maxLength: 600 }),
        fc.string({ maxLength: 600 }),
        fc.constantFrom("hosted", "self_hosted", undefined),
        (title, description, reason, vulnSource) => {
          const view = findingCardView(finding(title, description), { vuln_source: vulnSource, risk_reason: reason });
          expect(len(view.description)).toBeLessThanOrEqual(DESCRIPTION_MAX);
          expect(len(view.risk.reason)).toBeLessThanOrEqual(RISK_REASON_MAX);
        },
      ),
      { numRuns: 200 },
    );
  });

  it("truncate never exceeds max", () => {
    fc.assert(
      fc.property(fc.string({ unit: "binary", maxLength: 500 }), fc.integer({ min: 1, max: 300 }), (text, max) => {
        expect(len(truncate(text, max))).toBeLessThanOrEqual(max);
      }),
      { numRuns: 200 },
    );
  });

  it("collapsed details hold only present CVE/CVSS/EPSS fields; hasDetails iff one is present", () => {
    fc.assert(
      fc.property(
        fc.constantFrom("hosted", "self_hosted", undefined),
        maybe(fc.array(nonBlank, { maxLength: 4 })),
        maybe(nonBlank),
        maybe(nonBlank),
        maybe(fc.double({ noNaN: true, noDefaultInfinity: true })),
        (vulnSource, cve, cvss, vector, epss) => {
          const input = { vuln_source: vulnSource, cve, cvss, cvss_vector: vector, epss };
          const { details, hasDetails } = findingCardView(finding("t", "d"), input);
          const expectedCves = (cve ?? []).map((c) => c.trim());
          expect(details.cves).toEqual(expectedCves);
          expect(details.cvss).toBe(cvss?.trim());
          expect(details.cvssVector).toBe(vector?.trim());
          expect(details.epss).toBe(epss === undefined ? undefined : String(epss));
          for (const key of Object.keys(details)) {
            expect(["cves", "cvss", "cvssVector", "epss"]).toContain(key);
            if (key !== "cves") expect((details as Record<string, unknown>)[key]).toBeDefined();
          }
          const anyPresent =
            expectedCves.length > 0 || cvss !== undefined || vector !== undefined || epss !== undefined;
          expect(hasDetails).toBe(anyPresent);
        },
      ),
      { numRuns: 200 },
    );
  });
});
