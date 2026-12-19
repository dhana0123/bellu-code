import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { DEFAULT_VIEW, parseView, projectGroups, toggleIn } from "./project-view";

const p = (key: string, name = key) => ({ key, name, hue: "blue", lastActivity: 0 }) as never;
const s = (id: string, project_id: string) => ({ id, project_id, title: id, time_updated: 0 }) as never;
const projects = [p("b", "Beta"), p("a", "Alpha")];
const sessions = [s("1", "a"), s("2", "a"), s("3", "b")];

describe("project view", () => {
  it("keeps the given order or sorts by name", () => {
    expect(projectGroups(projects, sessions, DEFAULT_VIEW, null).map((g) => g.project.key)).toEqual(["b", "a"]);
    expect(projectGroups(projects, sessions, { ...DEFAULT_VIEW, order: "name" }, null).map((g) => g.project.key)).toEqual(["a", "b"]);
  });
  it("shows only the current session of a collapsed project", () => {
    const view = { ...DEFAULT_VIEW, collapsed: ["a"] };
    const a = projectGroups(projects, sessions, view, "2").find((g) => g.project.key === "a")!;
    expect(a.collapsed).toBe(true);
    expect(a.sessions.map((x) => (x as { id: string }).id)).toEqual(["2"]);
    expect(a.total).toBe(2);
    expect(projectGroups(projects, sessions, view, "3").find((g) => g.project.key === "a")!.sessions).toEqual([]);
  });
  it("hides unticked projects unless they hold the current session", () => {
    const view = { ...DEFAULT_VIEW, hidden: ["a"] };
    expect(projectGroups(projects, sessions, view, null).map((g) => g.project.key)).toEqual(["b"]);
    expect(projectGroups(projects, sessions, view, "1").map((g) => g.project.key)).toEqual(["b", "a"]);
  });
  it("reads bad stored values as the default", () => {
    expect(parseView("not json")).toEqual(DEFAULT_VIEW);
    expect(parseView('{"collapsed":[1,"a"],"order":"x"}')).toEqual({ collapsed: ["a"], hidden: [], order: "recent" });
  });
  it("toggles keys in a list without duplicates", () => {
    fc.assert(
      fc.property(fc.uniqueArray(fc.constantFrom("a", "b", "c")), fc.constantFrom("a", "b", "c"), fc.boolean(), (list, key, on) => {
        const out = toggleIn(list, key, on);
        expect(out.includes(key)).toBe(on);
        expect(new Set(out).size).toBe(out.length);
      }),
    );
  });
});
