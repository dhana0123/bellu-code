import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { addUsed, parseUsed, serializeUsed, USED_MAX } from "./used-set";

// Feature: multi-project-workspaces, Property 15: Used set is bounded and tolerant
// **Validates: Requirements 5.6, 5.7**
describe("used set", () => {
  it("is bounded, unique, ends with the last added id and round-trips", () => {
    fc.assert(
      fc.property(fc.array(fc.integer({ min: 0, max: 400 }).map(String), { maxLength: 700 }), (ids) => {
        const set = ids.reduce<string[]>(addUsed, []);
        expect(set.length).toBeLessThanOrEqual(USED_MAX);
        expect(new Set(set).size).toBe(set.length);
        if (ids.length) expect(set.at(-1)).toBe(ids.at(-1));
        expect(parseUsed(serializeUsed(set))).toEqual(set);
      }),
      { numRuns: 100 },
    );
  });
  it("reads anything but a JSON string array as empty", () => {
    fc.assert(
      fc.property(fc.string(), (raw) => {
        const r = parseUsed(raw);
        expect(Array.isArray(r) && r.every((x) => typeof x === "string")).toBe(true);
      }),
      { numRuns: 100 },
    );
    for (const raw of [null, "", "{", "{}", "[1]", '["a",2]', "null"]) expect(parseUsed(raw)).toEqual([]);
    expect(parseUsed('["a","b"]')).toEqual(["a", "b"]);
  });
});
