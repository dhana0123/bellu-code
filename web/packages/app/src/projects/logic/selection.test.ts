import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { parseSelection, resolveSelection, serializeSelection, type Selection, type Target } from "./selection";

const target: fc.Arbitrary<Target> = fc.oneof(
  fc.constant<Target>({ kind: "local-repo" }),
  fc.constant<Target>({ kind: "new-worktree" }),
  fc.string({ minLength: 1 }).map<Target>((directory) => ({ kind: "worktree", directory })),
);
const selection: fc.Arbitrary<Selection> = fc.record({
  location: fc.constant<"local">("local"),
  projectId: fc.string({ minLength: 1 }),
  target,
});

// Feature: multi-project-workspaces, Property 14: Selection round trip and fallback
// **Validates: Requirements 4.13, 4.14, 9.3**
describe("selection", () => {
  it("round-trips through its serialised form", () => {
    fc.assert(
      fc.property(selection, (sel) => {
        expect(parseSelection(serializeSelection(sel))).toEqual(sel);
      }),
      { numRuns: 100 },
    );
  });
  it("never throws and always returns a local selection", () => {
    fc.assert(
      fc.property(fc.oneof(fc.string(), fc.json()), (raw) => {
        const r = parseSelection(raw, "cur");
        expect(r.location).toBe("local");
        expect(["local-repo", "new-worktree", "worktree"]).toContain(r.target.kind);
      }),
      { numRuns: 100 },
    );
  });
  it("keeps a listed present project, else falls back to the current one", () => {
    fc.assert(
      fc.property(
        selection,
        fc.array(fc.record({ key: fc.string({ minLength: 1 }), missing: fc.boolean() }), { maxLength: 6 }),
        (sel, projects) => {
          const r = resolveSelection(sel, projects, "cur");
          const hit = projects.find((p) => p.key === sel.projectId);
          if (hit && !hit.missing) expect(r).toEqual(sel);
          else expect(r).toEqual({ location: "local", projectId: "cur", target: { kind: "local-repo" } });
        },
      ),
      { numRuns: 100 },
    );
  });
});
