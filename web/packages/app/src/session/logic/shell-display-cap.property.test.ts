import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { SHELL_COLUMNS, shellCharCap } from "./shell-display";

describe("shellCharCap", () => {
  it("Property 2: Character cap formula", () => {
    // Feature: timeline-opencode-followups, Property 2: Character cap formula
    // Validates: Requirements 2.1
    fc.assert(
      fc.property(fc.integer({ min: -1000, max: 5000 }), fc.boolean(), (columns, running) => {
        const cap = shellCharCap(running, columns);
        expect(cap).toBe(10 * Math.max(20, columns - 8 - (running ? 2 : 0)));
        expect(cap).toBeGreaterThanOrEqual(200);
      }),
      { numRuns: 100 },
    );
  });

  it("defaults to 100 columns when none is passed", () => {
    expect(SHELL_COLUMNS).toBe(100);
    expect(shellCharCap(false)).toBe(shellCharCap(false, 100));
    expect(shellCharCap(true)).toBe(shellCharCap(true, 100));
    expect(shellCharCap(false)).toBe(920);
    expect(shellCharCap(true)).toBe(900);
  });
});
