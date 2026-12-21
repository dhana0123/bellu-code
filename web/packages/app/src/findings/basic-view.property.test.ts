import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { findingCardView } from "./finding-card-logic";
import { SEVERITIES, type Finding } from "./model";

const finding = (severity: Finding["severity"], title: string, description: string): Finding => ({
  id: "f1",
  ruleId: "r1",
  title,
  description,
  category: "vuln",
  type: "dependency",
  severity,
  status: "open",
  assetId: "a1",
  source: "bellu",
  firstSeen: "2024-01-01T00:00:00Z",
  lastSeen: "2024-01-01T00:00:00Z",
  occurrences: 1,
  evidence: [],
});

const scoreLike = fc.oneof(fc.string(), fc.double(), fc.integer(), fc.constant(null), fc.constant(undefined));

describe("basic finding view", () => {
  // Feature: onboarding-and-vuln-sources, Property 21: Basic finding view hides severity
  // **Validates: Requirements 12.4, 13.1**
  it("labels Basic, rates Unrated and exposes no CVSS/EPSS for any details", () => {
    fc.assert(
      fc.property(
        fc.constantFrom(...SEVERITIES),
        fc.string(),
        fc.string(),
        fc.dictionary(fc.string(), fc.anything()),
        scoreLike,
        scoreLike,
        scoreLike,
        scoreLike,
        scoreLike,
        (severity, title, description, extra, cvss, vector, epss, sev, risk) => {
          const details = {
            ...extra,
            vuln_source: "basic",
            cvss,
            cvss_vector: vector,
            epss,
            severity: sev,
            risk_reason: risk,
            cves: ["CVE-2024-0001"],
          };
          const view = findingCardView(finding(severity, title, description), details);
          expect(view.sourceLabel).toBe("Basic · OSV");
          expect(view.basic).toBe(true);
          expect(view.risk.rating).toBe("Unrated");
          expect(view.details).not.toHaveProperty("cvss");
          expect(view.details).not.toHaveProperty("cvssVector");
          expect(view.details).not.toHaveProperty("epss");
        },
      ),
      { numRuns: 200 },
    );
  });
});
