import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { isMissing, locationLabel, locationTooltip } from "./location";

describe("location properties", () => {
  it("Property 53: location label is the last two segments; missing-folder flag is read as is", () => {
    // Feature: skills-mcp-context-composer-parity, Property 53: The location label is the last two path segments; missing-folder detection matches the filesystem
    // Validates: Requirements 29.1, 29.3
    const seg = fc.stringMatching(/^[A-Za-z0-9._ -]{1,12}$/);
    fc.assert(
      fc.property(fc.array(seg, { minLength: 1, maxLength: 8 }), fc.boolean(), fc.boolean(), (segs, trailing, missing) => {
        const path = "/" + segs.join("/") + (trailing ? "/" : "");
        expect(locationLabel(path)).toBe(segs.slice(-2).join("/"));
        expect(locationLabel(path.replace(/\//g, "\\"))).toBe(segs.slice(-2).join("/"));
        expect(locationTooltip(path)).toBe(path);
        expect(isMissing({ directory_missing: missing })).toBe(missing);
      }),
      { numRuns: 100 },
    );
  });
});
