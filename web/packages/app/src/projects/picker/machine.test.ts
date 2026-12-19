import fc from "fast-check";
import { describe, expect, it } from "vitest";
import type { ProjectEntry } from "../../shell/logic/projects";
import { initialPickerState, pickerRows, reduce, type PickerState, type Row } from "./machine";

const ids = Array.from({ length: 14 }, (_, i) => `p${i}`);
const entry = fc.record({
  key: fc.constantFrom(...ids),
  name: fc.string({ maxLength: 8 }),
  hue: fc.constant("blue" as ProjectEntry["hue"]),
  lastActivity: fc.nat(1000),
  root: fc.oneof(fc.string({ maxLength: 10 }), fc.constantFrom("/a/b", "/Work/App", "/tmp/x")),
  color: fc.constant(""),
  lastUsed: fc.nat(1000),
  current: fc.boolean(),
  git: fc.boolean(),
  missing: fc.boolean(),
  sessionCount: fc.nat(5),
}) as fc.Arbitrary<ProjectEntry>;
const projectsArb = fc.array(entry, { maxLength: 20 });
const usedArb = fc.array(fc.constantFrom(...ids, "ghost"), { maxLength: 14 });
const queryArb = fc.oneof(fc.constant(""), fc.string({ maxLength: 4 }), fc.constantFrom("/a", "~/x", "app", " WORK ", "~"));
const stateArb = fc.record({
  step: fc.constant({ kind: "projects" } as PickerState["step"]),
  query: queryArb,
  othersOpen: fc.boolean(),
});

type ProjectRow = Extract<Row, { kind: "project" }>;
const projectRows = (rows: Row[]) => rows.filter((r): r is ProjectRow => r.kind === "project");

// Feature: multi-project-workspaces, Property 12: Picker rows
// **Validates: Requirements 4.3, 4.4, 4.10, 5.1, 5.2, 5.3, 5.5, 6.1**
describe("pickerRows", () => {
  it("satisfies the row rules for any projects, used set, query and othersOpen", () => {
    fc.assert(
      fc.property(stateArb, projectsArb, usedArb, (s, projects, used) => {
        const rows = pickerRows(s, projects, used);
        const needle = s.query.trim().toLowerCase();
        const searching = needle !== "";
        const usedSet = new Set(used);
        const pr = projectRows(rows);

        // matches the query, no duplicates, flags
        const keys = pr.map((r) => r.project.key);
        expect(new Set(keys).size).toBe(keys.length);
        for (const r of pr) {
          const p = r.project;
          if (searching) expect(p.name.toLowerCase().includes(needle) || p.root.toLowerCase().includes(needle)).toBe(true);
          expect(r.disabled).toBe(p.missing);
          expect(r.canDrill).toBe(p.git && !p.missing);
        }

        const othersIdx = rows.findIndex((r) => r.kind === "others");
        const recentRows = othersIdx === -1 ? pr : pr.filter((_, i) => rows.indexOf(pr[i]) < othersIdx);
        const otherRows = othersIdx === -1 ? [] : pr.filter((r) => rows.indexOf(r) > othersIdx);

        // recents: used only, lastUsed descending, capped without a query
        for (const r of recentRows) expect(usedSet.has(r.project.key)).toBe(true);
        for (let i = 1; i < recentRows.length; i++) {
          expect(recentRows[i - 1].project.lastUsed).toBeGreaterThanOrEqual(recentRows[i].project.lastUsed);
        }
        if (!searching) expect(recentRows.length).toBeLessThanOrEqual(8);

        // others: matching unused projects, count equals their number
        const seen = new Set<string>();
        const matching = projects.filter((p) => {
          if (seen.has(p.key)) return false;
          seen.add(p.key);
          return !searching || p.name.toLowerCase().includes(needle) || p.root.toLowerCase().includes(needle);
        });
        const expectedOthers = matching.filter((p) => !usedSet.has(p.key)).map((p) => p.key);
        const othersRow = rows[othersIdx];
        if (expectedOthers.length === 0) {
          expect(othersIdx).toBe(-1);
        } else {
          expect(othersRow).toEqual({ kind: "others", count: expectedOthers.length, open: searching || s.othersOpen });
          if (searching || s.othersOpen) {
            expect(otherRows.map((r) => r.project.key).sort()).toEqual([...expectedOthers].sort());
          } else {
            expect(otherRows).toEqual([]);
          }
        }

        // searching lists every matching used project
        if (searching) {
          expect(recentRows.map((r) => r.project.key).sort()).toEqual(
            matching.filter((p) => usedSet.has(p.key)).map((p) => p.key).sort(),
          );
        }

        // actions close the list; add-path leads when the query is a path
        expect(rows.slice(-2)).toEqual([
          { kind: "action", id: "add-project" },
          { kind: "action", id: "new-project" },
        ]);
        const t = s.query.trim();
        const isPath = t.startsWith("/") || t.startsWith("~/") || t === "~";
        expect(rows.filter((r) => r.kind === "add-path")).toEqual(isPath ? [{ kind: "add-path", path: t }] : []);
        if (isPath) expect(rows[0]).toEqual({ kind: "add-path", path: t });
      }),
    );
  });
});

describe("reduce", () => {
  it("handles query, toggle, drill, back and reset", () => {
    let s = reduce(initialPickerState, { type: "query", value: "ab" });
    expect(s.query).toBe("ab");
    s = reduce(s, { type: "toggleOthers" });
    expect(s.othersOpen).toBe(true);
    s = reduce(s, { type: "drill", projectId: "p1" });
    expect(s.step).toEqual({ kind: "worktrees", projectId: "p1" });
    s = reduce(s, { type: "back" });
    expect(s).toEqual({ step: { kind: "projects" }, query: "ab", othersOpen: true });
    expect(reduce(s, { type: "reset" })).toEqual(initialPickerState);
  });

  it("keeps the query on back for any state", () => {
    fc.assert(
      fc.property(queryArb, fc.boolean(), (query, othersOpen) => {
        const s = reduce({ step: { kind: "worktrees", projectId: "x" }, query, othersOpen }, { type: "back" });
        expect(s).toEqual({ step: { kind: "projects" }, query, othersOpen });
      }),
    );
  });
});
