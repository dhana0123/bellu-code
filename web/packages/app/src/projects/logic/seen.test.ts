import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { initMarkers, markSeen, parseSeen, unreadCount } from "./seen";

const sessions = fc.array(
  fc.record({ project_id: fc.constantFrom("a", "b", "c"), time_updated: fc.nat(1000) }),
  { maxLength: 20 },
);
const seen = fc.dictionary(fc.constantFrom("a", "b", "c"), fc.nat(1000));

// Feature: multi-project-workspaces, Property 16: Seen marker and unread count
// **Validates: Requirements 10.4, 10.5, 10.6, 10.7**
describe("seen markers", () => {
  it("counts sessions updated after the marker", () => {
    fc.assert(
      fc.property(sessions, seen, (ss, marks) => {
        for (const id of ["a", "b", "c"]) {
          const m = marks[id];
          const want = m === undefined ? 0 : ss.filter((s) => s.project_id === id && s.time_updated > m).length;
          expect(unreadCount(ss, marks, id)).toBe(want);
        }
      }),
      { numRuns: 100 },
    );
  });
  it("clears the count when marked at or after every session time", () => {
    fc.assert(
      fc.property(sessions, seen, fc.nat(100), (ss, marks, extra) => {
        const t = Math.max(0, ...ss.map((s) => s.time_updated)) + extra;
        expect(unreadCount(ss, markSeen(marks, "a", t), "a")).toBe(0);
      }),
      { numRuns: 100 },
    );
  });
  it("never lowers a marker", () => {
    fc.assert(
      fc.property(seen, fc.nat(1000), (marks, t) => {
        expect(markSeen(marks, "a", t).a).toBeGreaterThanOrEqual(marks.a ?? t);
        expect(markSeen(marks, "a", t).a).toBeGreaterThanOrEqual(t);
      }),
      { numRuns: 100 },
    );
  });
  it("initialises only projects without a marker", () => {
    fc.assert(
      fc.property(seen, fc.nat(1000), (marks, now) => {
        const r = initMarkers(marks, ["a", "b", "c"], now);
        for (const id of ["a", "b", "c"]) expect(r[id]).toBe(marks[id] ?? now);
      }),
      { numRuns: 100 },
    );
  });
  it("reads bad storage as empty", () => {
    expect(parseSeen("nope")).toEqual({});
    expect(parseSeen("[1]")).toEqual({});
    expect(parseSeen('{"a":5,"b":"x"}')).toEqual({ a: 5 });
  });
});
