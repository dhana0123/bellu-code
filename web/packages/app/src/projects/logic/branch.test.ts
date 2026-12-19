import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { worktreeBranch } from "./branch";

// Feature: multi-project-workspaces, Property 17: Worktree branch names
// **Validates: Requirements 6.8**
describe("worktreeBranch", () => {
  it("is a bellu/ name of lowercase letters, digits and dashes ending in the id tail", () => {
    fc.assert(
      fc.property(fc.string(), (id) => {
        const b = worktreeBranch(id);
        expect(b).toMatch(/^bellu\/[a-z0-9-]+$/);
        expect(worktreeBranch(id)).toBe(b);
        const tail = id.toLowerCase().replace(/[^a-z0-9]/g, "").slice(-8);
        if (tail) expect(b.endsWith(tail)).toBe(true);
      }),
      { numRuns: 100 },
    );
  });
  it("names a typical session id", () => {
    expect(worktreeBranch("ses_0123ABCDEFGH")).toBe("bellu/abcdefgh");
  });
});
