import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { fixPrompt, resolveProject } from "./fix-launcher";
import type { Finding } from "./store";

const text = fc.string({ minLength: 1, maxLength: 20 }).filter((s) => s.trim() === s && s !== "");
const finding = fc.record({
  id: text,
  ruleId: text,
  title: text,
  description: fc.string(),
  category: text,
  type: text,
  severity: fc.constantFrom("critical", "high", "medium", "low", "info"),
  status: fc.constant("open"),
  assetId: text,
  source: text,
  firstSeen: fc.constant("2024-01-01T00:00:00Z"),
  lastSeen: fc.constant("2024-01-01T00:00:00Z"),
  occurrences: fc.nat(),
  evidence: fc.array(
    fc.record({ kind: fc.constantFrom("file", "url"), ref: text, line: fc.option(fc.nat(), { nil: undefined }) }),
    { maxLength: 3 },
  ),
}) as fc.Arbitrary<Finding>;

describe("fix launcher", () => {
  // Feature: scan-findings-parity, Property 32: Fix prompt always contains the finding's identifying facts
  // **Validates: Requirements 18.2, 18.7**
  it("fix prompt contains title, severity, rule id and the file location", () => {
    fc.assert(
      fc.property(finding, fc.option(text, { nil: undefined }), (f, remediation) => {
        const prompt = fixPrompt(f, remediation ? { remediation } : undefined);
        expect(prompt).toContain(f.title);
        expect(prompt).toContain(f.severity);
        expect(prompt).toContain(f.ruleId);
        const file = f.evidence.find((e) => e.kind === "file");
        if (file) expect(prompt).toContain(file.ref);
        if (remediation) expect(prompt).toContain(remediation);
      }),
      { numRuns: 100 },
    );
  });

  // Feature: scan-findings-parity, Property 33: Project resolution for Fix is a consistent lookup
  // **Validates: Requirements 18.2, 18.3**
  it("resolves the project of the scan root with the finding's asset id, else undefined", () => {
    const root = fc.record({ path: text, assetId: fc.option(text, { nil: undefined }) });
    const project = text.map((r) => ({ root: r }));
    fc.assert(
      fc.property(finding, fc.array(root, { maxLength: 5 }), fc.array(project, { maxLength: 5 }), (f, roots, projects) => {
        const got = resolveProject(f, roots, projects);
        expect(resolveProject(f, roots, projects)).toBe(got);
        const expected = roots
          .filter((r) => r.assetId === f.assetId)
          .map((r) => projects.find((p) => p.root.replace(/[\\/]+$/, "") === r.path.replace(/[\\/]+$/, "")))
          .find((p) => p !== undefined);
        expect(got).toBe(expected);
        if (got) expect(projects).toContain(got);
      }),
      { numRuns: 100 },
    );
  });
});
