import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { projectOptions, resolveSelection } from "./project-options";

const text = fc.string({ minLength: 1 });
const project = fc.record({ key: text, name: text, hue: fc.constant("blue" as never), root: text });
const root = fc.record({ path: text, assetId: fc.option(text, { nil: undefined }) });

describe("project switcher resolution", () => {
  // Feature: scan-findings-parity, Property 20: Project switcher entries always resolve to a name or the raw asset id
  // **Validates: Requirements 11.1, 11.3, 11.4**
  it("shows the project name when a root maps to it, else the raw asset id, and never throws", () => {
    fc.assert(
      fc.property(fc.array(project, { maxLength: 8 }), fc.array(root, { maxLength: 8 }), fc.string(), (projects, roots, asset) => {
        const options = projectOptions(projects, roots);
        expect(options).toHaveLength(projects.length);
        const sel = resolveSelection(asset, options);
        expect(sel.label.length).toBeGreaterThan(0);
        const match = options.find((o) => o.assetId === asset);
        if (asset === "") expect(sel).toMatchObject({ kind: "all", label: "All projects" });
        else if (match) expect(sel).toMatchObject({ kind: "project", label: match.name });
        else expect(sel).toEqual({ kind: "raw", label: asset });
      }),
      { numRuns: 200 },
    );
  });

  it("disables exactly the projects without a scan root asset id", () => {
    fc.assert(
      fc.property(fc.array(project, { maxLength: 8 }), fc.array(root, { maxLength: 8 }), (projects, roots) => {
        projectOptions(projects, roots).forEach((o, i) => {
          const id = roots.find((r) => r.path === projects[i]!.root && r.assetId)?.assetId;
          expect(o.disabled).toBe(!id);
          expect(o.assetId).toBe(id);
          expect(o.hint).toBe(id ? undefined : "Not scanned yet");
        });
      }),
      { numRuns: 200 },
    );
  });
});
