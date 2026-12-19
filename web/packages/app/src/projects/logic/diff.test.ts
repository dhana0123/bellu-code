import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { diffProject, type ProjectForm } from "./diff";
import { PALETTE } from "./palette";

const form: fc.Arbitrary<ProjectForm> = fc.record({
  name: fc.string({ minLength: 1, maxLength: 8 }),
  color: fc.constantFrom("" as const, ...PALETTE),
});

// Feature: multi-project-workspaces, Property 20: Edit patch contains only changes
// **Validates: Requirements 11.2**
describe("diffProject", () => {
  it("has exactly the keys whose trimmed value differs", () => {
    fc.assert(
      fc.property(form, form, fc.constantFrom("", " ", "  "), (a, b, pad) => {
        const patch = diffProject(a, { ...b, name: pad + b.name + pad });
        const keys: string[] = [];
        if (b.name.trim() !== a.name) keys.push("name");
        if (b.color !== a.color) keys.push("color");
        expect(Object.keys(patch).sort()).toEqual(keys.sort());
        if ("name" in patch) expect(patch.name).toBe(b.name.trim());
      }),
      { numRuns: 100 },
    );
  });
  it("is empty when nothing changed", () => {
    expect(diffProject({ name: "A", color: "red" }, { name: " A ", color: "red" })).toEqual({});
  });
});
