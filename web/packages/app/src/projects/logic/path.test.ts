import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { breadcrumbs, classifyQuery, cleanPath, joinPath, validateFolderName } from "./path";

describe("path helpers", () => {
  it("joins with one slash", () => {
    expect(joinPath("~", "app")).toBe("~/app");
    expect(joinPath("/home/u/", "app")).toBe("/home/u/app");
    expect(joinPath("/", "app")).toBe("/app");
  });
  it("builds breadcrumbs for home and absolute paths", () => {
    expect(breadcrumbs("/a/b").map((c) => c.path)).toEqual(["/", "/a", "/a/b"]);
    expect(breadcrumbs("~/x").map((c) => c.path)).toEqual(["~", "~/x"]);
  });

  // Feature: multi-project-workspaces, Property 13: Path query classification
  // **Validates: Requirements 4.5**
  it("classifies a query as a path exactly when it starts like one", () => {
    fc.assert(
      fc.property(fc.string(), (q) => {
        const t = q.trim();
        const r = classifyQuery(q);
        if (t.startsWith("/") || t.startsWith("~/") || t === "~") expect(r).toEqual({ kind: "path", path: t });
        else expect(r.kind).toBe("text");
      }),
      { numRuns: 100 },
    );
  });

  // Feature: multi-project-workspaces, Property 22: Folder name validation and breadcrumbs
  // **Validates: Requirements 8.3, 7.2**
  it("accepts a folder name exactly when it is a plain non-empty name", () => {
    fc.assert(
      fc.property(fc.string({ unit: "binary" }), (name) => {
        const t = name.trim();
        const ok = t !== "" && t !== "." && t !== ".." && !/[/\\\u0000-\u001f\u007f]/.test(t);
        expect(validateFolderName(name) === null).toBe(ok);
      }),
      { numRuns: 100 },
    );
  });
  it("joins breadcrumb segments back to the cleaned path", () => {
    const seg = fc.string({ minLength: 1, maxLength: 6 }).filter((s) => !s.includes("/") && s !== "." && s !== "..");
    fc.assert(
      fc.property(fc.array(fc.oneof(seg, fc.constantFrom("", ".", "..")), { maxLength: 8 }), (parts) => {
        const path = "/" + parts.join("/");
        const crumbs = breadcrumbs(path);
        expect("/" + crumbs.slice(1).map((c) => c.name).join("/")).toBe(cleanPath(path));
        expect(crumbs.at(-1)?.path).toBe(cleanPath(path));
      }),
      { numRuns: 100 },
    );
  });
});
