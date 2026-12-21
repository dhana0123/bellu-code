import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { findingCardView, sourceLabel } from "./finding-card-logic";
import type { Finding } from "./model";

const finding: Finding = {
  id: "f1",
  ruleId: "r1",
  title: "t",
  description: "d",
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
};

const LABELS: Record<string, string> = {
  basic: "Basic · OSV",
  hosted: "Full · Hosted",
  self_hosted: "Full · Self-hosted",
};
const known = ["basic", "hosted", "self_hosted"];
const findingSource = fc.oneof(
  fc.constantFrom(...known),
  fc.constant(undefined),
  fc.constant(null),
  fc.string().filter((s) => !known.includes(s)),
);
const activeSource = fc.oneof(fc.constantFrom(...known), fc.constant(undefined), fc.string());

describe("card source label", () => {
  // Feature: onboarding-and-vuln-sources, Property 24: Card source label comes from the finding
  // **Validates: Requirements 13.4**
  it("uses the finding's own vuln_source regardless of the active source", () => {
    fc.assert(
      fc.property(findingSource, activeSource, activeSource, (own, active, activeCfg) => {
        const details: Record<string, unknown> = { active_source: active, activeSource: activeCfg, source: active };
        if (own !== undefined) details.vuln_source = own;
        const expected = typeof own === "string" ? LABELS[own] : undefined;
        expect(findingCardView(finding, details).sourceLabel).toBe(expected);
        expect(sourceLabel(own)).toBe(expected);
      }),
      { numRuns: 200 },
    );
  });
});
