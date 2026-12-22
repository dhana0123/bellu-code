import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { DEFAULT_VIEW, parseView, projectGroups, sortRecent, toggleIn } from "./project-view";
import type { ProjectEntry } from "./projects";

const p = (key: string, name = key, lastActivity = 0) => ({ key, name, hue: "blue", lastActivity }) as never;
const s = (id: string, project_id: string) => ({ id, project_id, title: id, time_updated: 0 }) as never;
const projects = [p("b", "Beta", 9), p("a", "Alpha", 5)];
const sessions = [s("1", "a"), s("2", "a"), s("3", "b")];

describe("project view", () => {
  it("orders by recent activity or by name", () => {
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
  it("leaves sessions closed from the sidebar out of the list and the count", () => {
    const view = { ...DEFAULT_VIEW, hiddenSessions: ["1"] };
    const a = projectGroups(projects, sessions, view, null).find((g) => g.project.key === "a")!;
    expect(a.sessions.map((x) => (x as { id: string }).id)).toEqual(["2"]);
    expect(a.total).toBe(1);
    // The project stays listed with no sessions once every session is closed.
    const empty = projectGroups(projects, sessions, { ...DEFAULT_VIEW, hiddenSessions: ["1", "2"] }, null).find((g) => g.project.key === "a")!;
    expect(empty.sessions).toEqual([]);
    expect(empty.total).toBe(0);
  });
  it("reads bad stored values as the default", () => {
    expect(parseView("not json")).toEqual(DEFAULT_VIEW);
    expect(parseView('{"collapsed":[1,"a"],"order":"x"}')).toEqual({ collapsed: ["a"], hidden: [], hiddenSessions: [], order: "recent" });
    expect(parseView('{"hiddenSessions":["s1",2]}').hiddenSessions).toEqual(["s1"]);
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

// Feature: multi-project-workspaces, Property 21: Sidebar recent order
// **Validates: Requirements 15.3**
describe("sortRecent", () => {
  it("orders by activity descending, then key, and is idempotent", () => {
    fc.assert(
      fc.property(
        fc.uniqueArray(fc.record({ key: fc.string({ minLength: 1, maxLength: 3 }), lastActivity: fc.nat(5) }), {
          selector: (p) => p.key,
          maxLength: 8,
        }),
        (list) => {
          const entries = list.map((x) => ({ ...x, name: x.key, hue: "blue" }) as never as ProjectEntry);
          const once = sortRecent(entries);
          for (let i = 1; i < once.length; i++) {
            const [a, b] = [once[i - 1], once[i]];
            expect(a.lastActivity > b.lastActivity || (a.lastActivity === b.lastActivity && a.key < b.key)).toBe(true);
          }
          expect(sortRecent(once)).toEqual(once);
        },
      ),
      { numRuns: 100 },
    );
  });
});
