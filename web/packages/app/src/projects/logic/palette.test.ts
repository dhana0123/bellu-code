import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { tileHue } from "../../shell/logic/projects";
import { isPalette, PALETTE, projectHue } from "./palette";

describe("projectHue", () => {
  it("has the nine theme names", () => {
    expect(PALETTE).toHaveLength(9);
    expect(isPalette("orange")).toBe(true);
    expect(isPalette("")).toBe(false);
  });

  // Feature: multi-project-workspaces, Property 19: Tile hue
  // **Validates: Requirements 3.6**
  it("uses the colour when it is a palette name, else the stable id hue", () => {
    fc.assert(
      fc.property(fc.string(), fc.oneof(fc.constantFrom(...PALETTE), fc.constant(""), fc.string()), (id, color) => {
        const hue = projectHue({ id, color });
        expect(hue).toBe(isPalette(color) ? color : tileHue(id));
        expect(projectHue({ id, color })).toBe(hue);
      }),
      { numRuns: 100 },
    );
  });
});
