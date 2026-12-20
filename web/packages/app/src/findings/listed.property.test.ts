import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { listedRows, toggleSeverity } from "./listed";

const SEV = ["critical", "high", "medium", "low", "info"] as const;
const severity = fc.constantFrom(...SEV);
const filter = fc.constantFrom("all", ...SEV);
const row = fc.record({ id: fc.string(), severity });

describe("summary severity rules", () => {
  // Feature: scan-findings-parity, Property 21: Severity card toggle is idempotent under double activation
  // **Validates: Requirements 12.2, 12.3**
  it("activating a card twice restores the original filter when it was clear or another severity", () => {
    fc.assert(
      fc.property(filter, severity, (current, sev) => {
        const once = toggleSeverity(current, sev);
        const twice = toggleSeverity(once, sev);
        // First activation selects, or clears when already active.
        expect(once).toBe(current === sev ? "all" : sev);
        // Selecting then deselecting returns to the start unless the start was this very severity.
        if (current !== sev) expect(twice).toBe("all");
        else expect(twice).toBe(sev);
      }),
      { numRuns: 200 },
    );
  });

  it("select then deselect from a clear filter returns to clear", () => {
    fc.assert(
      fc.property(severity, (sev) => {
        expect(toggleSeverity(toggleSeverity("all", sev), sev)).toBe("all");
      }),
      { numRuns: 100 },
    );
  });

  // Feature: scan-findings-parity, Property 22: Info rows are hidden unless the severity filter is info
  // **Validates: Requirements 12.5**
  it("excludes info rows if and only if the filter is not info", () => {
    fc.assert(
      fc.property(fc.array(row), filter, (rows, f) => {
        const out = listedRows(rows, f);
        expect(out.some((r) => r.severity === "info")).toBe(f === "info" && rows.some((r) => r.severity === "info"));
        expect(out).toEqual(f === "info" ? rows : rows.filter((r) => r.severity !== "info"));
      }),
      { numRuns: 200 },
    );
  });
});
