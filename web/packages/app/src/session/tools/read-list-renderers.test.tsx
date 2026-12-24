import type { Part } from "@bellucode/client";
import { render } from "@solidjs/testing-library";
import { describe, expect, it } from "vitest";
import { describePart } from "../parts";
import { parseResult } from "./list-renderer";
import { lineRange } from "./read-renderer";
import { rendererFor } from "./registry";
import type { ToolView } from "./types";

function mount(tool: string, input: unknown, output = "", metadata?: Record<string, unknown>, status = "completed") {
  const part: Part = {
    id: "t", message_id: "m", ordinal: 0, type: "tool", session_id: "s", time_created: 1000, time_updated: 2000,
    data: { tool, status, input, output, ...(metadata ? { metadata } : {}) },
  };
  const view = describePart(part) as ToolView;
  const R = rendererFor(tool);
  return render(() => <R part={part} view={view} sessionId="s" />).container;
}

describe("read renderer", () => {
  it("shows path, range and output preview", () => {
    const c = mount("read", { path: "a/b.ts", offset: 10, limit: 5 }, "x\ny");
    expect(c.querySelector("[data-inline-label]")?.textContent).toBe("Read a/b.ts:10-14");
    expect(c.querySelector("[data-tool-output]")?.textContent).toBe("x\ny");
  });
  it("shows an image for png metadata and not for svg", () => {
    const c = mount("read", { path: "i.png" }, "Image", { mime: "image/png", base64: "AAAA" });
    expect(c.querySelector("[data-read-image]")?.getAttribute("src")).toBe("data:image/png;base64,AAAA");
    const s = mount("read", { path: "i.svg" }, "Image", { mime: "image/svg+xml", base64: "AAAA" });
    expect(s.querySelector("[data-read-image]")).toBeNull();
  });
  it("falls back to Generic on malformed input", () => {
    const c = mount("read", "not json{");
    expect(c.querySelector("[data-inline-label]")?.textContent).not.toContain("Read ");
    expect(c.querySelector('[data-part="tool"]')).not.toBeNull();
  });
  it("formats ranges", () => {
    expect(lineRange()).toBe("");
    expect(lineRange(3)).toBe("from line 3");
    expect(lineRange(undefined, 4)).toBe("lines 1-4");
  });
});

describe("list/glob/grep renderer", () => {
  it("lists glob results with count in header and text-only paths", () => {
    const c = mount("glob", { pattern: "**/*.ts" }, "a.ts\n<b>.ts", { count: 2 });
    expect(c.querySelector("[data-inline-label]")?.textContent).toBe('Glob "**/*.ts" (2 matches)');
    expect(c.querySelectorAll("[data-list-results] li").length).toBe(2);
    expect(c.querySelector("[data-list-results] b")).toBeNull();
  });
  it("lists directory entries skipping the header line", () => {
    const r = parseResult("list", "Listed ., 2 entries\nsrc/\na.go", { count: 2 });
    expect(r.paths).toEqual(["src/", "a.go"]);
  });
  it("shows grep files with match lines", () => {
    const out = "Found 2 matches\na.go:\n  Line 3: foo()\n  Line 9: foo(1)";
    const c = mount("grep", { pattern: "foo" }, out, { matches: 2 });
    expect(c.querySelectorAll("[data-grep-match]").length).toBe(2);
    expect(c.querySelector("[data-inline-label]")?.textContent).toBe('Grep "foo" (2 matches)');
  });
  it("labels a path-scoped grep and a single match", () => {
    const c = mount("grep", { pattern: "foo", path: "src" }, "a.go:\n  Line 3: foo()", { matches: 1 });
    expect(c.querySelector("[data-inline-label]")?.textContent).toBe('Grep "foo" in src (1 match)');
  });
  it("falls back to Generic when the pattern is missing", () => {
    expect(mount("grep", { path: "x" }).querySelector("[data-list-results]")).toBeNull();
    expect(mount("glob", "oops").querySelector("[data-list-results]")).toBeNull();
  });
});
