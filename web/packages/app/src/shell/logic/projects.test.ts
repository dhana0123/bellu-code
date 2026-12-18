import { describe, expect, it } from "vitest";
import { deriveProjects, TILE_HUES, tileHue } from "./projects";

describe("tileHue", () => {
  it("is stable and within the nine hues", () => {
    expect(TILE_HUES).toHaveLength(9);
    for (const k of ["", "a", "project-123", "ünï"]) {
      expect(TILE_HUES).toContain(tileHue(k));
      expect(tileHue(k)).toBe(tileHue(k));
    }
  });
});

describe("deriveProjects", () => {
  const s = (project_id: string, time_updated: number) => ({ project_id, time_updated });
  it("dedupes, takes max activity, orders by activity then key", () => {
    const r = deriveProjects([s("b", 5), s("a", 5), s("b", 9), s("c", 1)], new Map());
    expect(r.map((p) => [p.key, p.lastActivity])).toEqual([["b", 9], ["a", 5], ["c", 1]]);
  });
  it("names by map, default project, then 8-char key", () => {
    const r = deriveProjects([s("mapped", 3), s("global", 2), s("0123456789abcdef", 1)], new Map([["mapped", "Mine"]]), "global");
    expect(r.map((p) => p.name)).toEqual(["Mine", "Current project", "01234567"]);
    expect(r[2].hue).toBe(tileHue("0123456789abcdef"));
  });
  it("returns empty for no sessions", () => {
    expect(deriveProjects([])).toEqual([]);
  });
});
