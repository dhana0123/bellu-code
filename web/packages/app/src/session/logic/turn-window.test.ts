import { describe, expect, it } from "vitest";
import { createHeightCache, visibleTurns } from "./turn-window";

const turns = (n: number, h = 100) => Array.from({ length: n }, (_, i) => ({ key: `t${i}`, height: h }));

describe("visibleTurns", () => {
  it("turns far from the viewport become spacers with their cached height", () => {
    const w = visibleTurns(turns(20), 1000, 300, 150);
    expect(w.mounted.has("t0")).toBe(false);
    expect(w.spacer.get("t0")).toBe(100);
    expect(w.spacer.get("t19")).toBeUndefined();
  });

  it("turns near the viewport mount", () => {
    const w = visibleTurns(turns(20), 1000, 300, 150);
    for (const k of ["t9", "t10", "t12", "t13", "t14"]) expect(w.mounted.has(k)).toBe(true);
    expect(w.mounted.has("t7")).toBe(false);
  });

  it("always mounts the last turn", () => {
    const w = visibleTurns(turns(20), 0, 100, 0);
    expect(w.mounted.has("t19")).toBe(true);
    expect(w.spacer.has("t19")).toBe(false);
  });

  it("mounts an uncached turn and counts it as 0 for offsets", () => {
    const l = turns(10);
    l[1] = { key: "t1" } as (typeof l)[number];
    const w = visibleTurns(l, 800, 100, 0);
    expect(w.mounted.has("t1")).toBe(true);
    // offsets: t0 0-100, t1 100-100, t2 100-200 ... t9 800-900
    expect(w.mounted.has("t8")).toBe(true);
    expect(w.spacer.has("t2")).toBe(true);
  });

  it("handles an empty list", () => {
    const w = visibleTurns([], 0, 100, 10);
    expect(w.mounted.size).toBe(0);
  });
});

describe("createHeightCache", () => {
  it("isolates sessions and clears one without touching others", () => {
    const c = createHeightCache();
    c.set("a", "t0", 10);
    c.set("b", "t0", 20);
    expect(c.get("a", "t0")).toBe(10);
    expect(c.get("b", "t0")).toBe(20);
    expect(c.get("a", "x")).toBeUndefined();
    c.clear("a");
    expect(c.get("a", "t0")).toBeUndefined();
    expect(c.get("b", "t0")).toBe(20);
  });
});
