import { describe, expect, it } from "vitest";
import { filterByProject, toggleProject, validSelection } from "./selection";

describe("project selection", () => {
  it("selects, switches and clears on re-select", () => {
    expect(toggleProject(undefined, "p1")).toBe("p1");
    expect(toggleProject("p1", "p2")).toBe("p2");
    expect(toggleProject("p1", "p1")).toBeUndefined();
  });
  it("filters sessions by project and keeps order", () => {
    const list = [{ project_id: "a", n: 1 }, { project_id: "b", n: 2 }, { project_id: "a", n: 3 }];
    expect(filterByProject(list, "a").map((x) => x.n)).toEqual([1, 3]);
    expect(filterByProject(list, undefined)).toEqual(list);
  });
  it("drops a stored key with no project", () => {
    expect(validSelection("a", ["a", "b"])).toBe("a");
    expect(validSelection("z", ["a"])).toBeUndefined();
    expect(validSelection(undefined, ["a"])).toBeUndefined();
  });
});
