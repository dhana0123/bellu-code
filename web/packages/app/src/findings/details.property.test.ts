import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { detailsView } from "./details";

describe("details view", () => {
  // Feature: scan-findings-parity, Property 27: Details view safely classifies references and never throws on missing fields
  // **Validates: Requirements 15.4, 15.5, 15.6, 15.7**
  it("never throws and always returns arrays for any input", () => {
    fc.assert(
      fc.property(fc.anything(), (input) => {
        const view = detailsView(input);
        expect(Array.isArray(view.cves)).toBe(true);
        expect(Array.isArray(view.cwes)).toBe(true);
        expect(Array.isArray(view.references)).toBe(true);
      }),
      { numRuns: 200 },
    );
  });

  it("links only http(s) references and keeps every other entry as text", () => {
    const web = fc.webUrl().map((u) => u.trim());
    const other = fc.constantFrom("javascript:alert(1)", "data:text/html,x", "ftp://h/x", "file:///etc/passwd", "see advisory", "CVE-2024-1");
    fc.assert(
      fc.property(fc.array(fc.oneof(web, other)), (refs) => {
        const out = detailsView({ references: refs }).references;
        expect(out.length).toBe(refs.length);
        out.forEach((ref, i) => {
          expect(ref.text).toBe(refs[i]);
          const isWeb = /^https?:\/\//i.test(refs[i]);
          expect(ref.kind).toBe(isWeb ? "link" : "text");
          if (ref.kind === "link") expect(/^https?:/.test(ref.href)).toBe(true);
        });
      }),
      { numRuns: 200 },
    );
  });

  it("copies cve and cwe ids and prefers remediation over fixed_version", () => {
    const id = fc.stringMatching(/^[A-Z0-9-]{3,12}$/);
    fc.assert(
      fc.property(fc.array(id), fc.array(id), fc.string({ minLength: 1 }).filter((s) => s.trim() !== ""), (cve, cwe, fix) => {
        const view = detailsView({ cve, cwe, remediation: fix, fixed_version: "9.9.9" });
        expect(view.cves).toEqual(cve);
        expect(view.cwes).toEqual(cwe);
        expect(view.remediation).toBe(fix);
        expect(detailsView({ fixed_version: "9.9.9" }).remediation).toBe("9.9.9");
        expect(detailsView({}).remediation).toBeUndefined();
      }),
      { numRuns: 200 },
    );
  });
});
