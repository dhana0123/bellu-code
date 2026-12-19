import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { joinFront, rowsFor, splitFront } from "./skill-doc";

describe("skill doc", () => {
  it("splits the front matter from the body", () => {
    expect(splitFront("---\nname: s\n---\n# T\n")).toEqual({ front: "---\nname: s\n---\n", body: "# T\n" });
    expect(splitFront("# no front\n")).toEqual({ front: "", body: "# no front\n" });
  });
  it("joins back to the same text", () => {
    fc.assert(fc.property(fc.string({ unit: fc.constantFrom("-", "\n", "a", ":", " ", "---\n") }), (s) => {
      const d = splitFront(s);
      return joinFront(d.front, d.body) === s;
    }));
  });
  it("adds the line break after edited front matter", () => {
    expect(joinFront("---\nname: s\n---", "body")).toBe("---\nname: s\n---\nbody");
  });
  it("sizes text areas by line count", () => {
    expect(rowsFor("a\nb\n\n")).toBe(2);
    expect(rowsFor("")).toBe(1);
  });
});
