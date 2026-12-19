import { describe, expect, it } from "vitest";
import { TILE_HUES, tileHue } from "./projects";

describe("tileHue", () => {
  it("is stable and within the nine hues", () => {
    expect(TILE_HUES).toHaveLength(9);
    for (const k of ["", "a", "project-123", "ünï"]) {
      expect(TILE_HUES).toContain(tileHue(k));
      expect(tileHue(k)).toBe(tileHue(k));
    }
  });
});
