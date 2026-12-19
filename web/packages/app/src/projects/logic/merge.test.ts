import type { ProjectInfo } from "@bellucode/client";
import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { mergeProjects } from "./merge";

const ids = ["p1", "p2", "p3", "p4", "p5"];
const info = fc.record({
  id: fc.constantFrom(...ids),
  name: fc.string({ minLength: 1, maxLength: 10 }),
  root: fc.string(),
  color: fc.constantFrom("", "red", "blue"),
  time_created: fc.nat(1000),
  last_used: fc.nat(1000),
  current: fc.boolean(),
  git: fc.boolean(),
  missing: fc.constantFrom(true as const, undefined),
}) as fc.Arbitrary<ProjectInfo>;
const sess = fc.record({ project_id: fc.constantFrom(...ids, "ghost"), time_updated: fc.nat(1000) });

// Feature: multi-project-workspaces, Property 11: Merged project list
// **Validates: Requirements 3.1, 3.3, 3.4**
describe("mergeProjects", () => {
  it("has one entry per server project with server names and own session counts", () => {
    fc.assert(
      fc.property(fc.array(info, { maxLength: 8 }), fc.array(sess, { maxLength: 20 }), (server, sessions) => {
        const out = mergeProjects(server, sessions);
        const serverIds = [...new Set(server.map((p) => p.id))];
        expect(out.map((e) => e.key)).toEqual(serverIds);
        for (const e of out) {
          const first = server.find((p) => p.id === e.key)!;
          expect(e.name).toBe(first.name);
          expect(e.missing).toBe(first.missing === true);
          expect(e.sessionCount).toBe(sessions.filter((s) => s.project_id === e.key).length);
        }
        expect(out.some((e) => e.key === "ghost")).toBe(false);
      }),
      { numRuns: 100 },
    );
  });
  it("keeps a project without sessions and takes the later of last use and newest session", () => {
    const p = { id: "x", name: "Real", root: "/r", color: "", time_created: 1, last_used: 7, current: false, git: true } as ProjectInfo;
    expect(mergeProjects([p], [])[0]).toMatchObject({ name: "Real", sessionCount: 0, lastActivity: 7, lastUsed: 7 });
    expect(mergeProjects([p], [{ project_id: "x", time_updated: 9 }])[0].lastActivity).toBe(9);
  });
});
