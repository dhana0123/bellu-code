import type { Message, Part } from "@bellucode/client";
import { describe, expect, it } from "vitest";
import { annotateLinks, fileLinkTargets, parseFileTarget } from "./links";
import { renderMarkdown } from "../markdown";

const mount = (md: string, known: string[] = []) => {
  const el = document.createElement("div");
  el.innerHTML = renderMarkdown(md);
  annotateLinks(el, new Set(known));
  return el;
};

describe("fileLinkTargets", () => {
  it("unions changed_files with read/write/edit paths only", () => {
    const msgs = [{ id: "m1", changed_files: ["a.go", "./b.go"] }] as unknown as Message[];
    const tool = (id: string, t: string, path: string) => ({ id, type: "tool", data: { tool: t, input: { path } } }) as unknown as Part;
    const parts = { m1: [tool("1", "read", "r.ts"), tool("2", "edit", "e.ts"), tool("3", "write", "w.ts"), tool("4", "bash", "x.ts")] };
    expect([...fileLinkTargets(msgs, parts)].sort()).toEqual(["a.go", "b.go", "e.ts", "r.ts", "w.ts"]);
  });
});

describe("parseFileTarget", () => {
  it("reads line and column suffixes", () => {
    expect(parseFileTarget("src/a.ts")).toEqual({ path: "src/a.ts" });
    expect(parseFileTarget("src/a.ts:12")).toEqual({ path: "src/a.ts", line: 12 });
    expect(parseFileTarget("./src/a.ts:12:3")).toEqual({ path: "src/a.ts", line: 12 });
  });
});

describe("annotateLinks", () => {
  it("turns schemeless markdown link targets into file links", () => {
    const el = mount("[see](src/a.ts:7) and [web](https://x.dev) and [top](#top)");
    const f = el.querySelector("[data-file-path]");
    expect(f?.getAttribute("data-file-path")).toBe("src/a.ts");
    expect(f?.getAttribute("data-line")).toBe("7");
    expect(f?.getAttribute("role")).toBe("link");
    expect(f?.getAttribute("tabindex")).toBe("0");
    expect(el.querySelectorAll("[data-file-path]")).toHaveLength(1);
    expect(el.querySelectorAll("a")).toHaveLength(2);
  });
  it("links known paths in text and inline code, with line suffix", () => {
    const el = mount("edited src/a.ts:4 and `src/b.ts` but not src/a.tsx or other.ts", ["src/a.ts", "src/b.ts"]);
    const got = [...el.querySelectorAll("[data-file-path]")].map((e) => [e.getAttribute("data-file-path"), e.getAttribute("data-line")]);
    expect(got).toEqual([["src/a.ts", "4"], ["src/b.ts", null]]);
  });
  it("links session ids", () => {
    const el = mount("see ses_abc123 now");
    expect(el.querySelector("[data-session-id]")?.getAttribute("data-session-id")).toBe("ses_abc123");
    expect(el.textContent).toBe("see ses_abc123 now\n");
  });
  it("leaves fenced code blocks alone", () => {
    const el = mount("```\nsrc/a.ts ses_abc\n[x](src/a.ts)\n```", ["src/a.ts"]);
    expect(el.querySelector("[data-file-path],[data-session-id]")).toBeNull();
  });
  it("renders markup in paths and ids as text", () => {
    const el = mount("[x](<a\"><img src=x onerror=1>.ts) <b>ses_q</b>");
    expect(el.querySelector("img")).toBeNull();
    expect(el.querySelector("b")).toBeNull();
  });
  it("is idempotent", () => {
    const el = mount("ses_abc", []);
    annotateLinks(el, new Set());
    expect(el.querySelectorAll("[data-session-id]")).toHaveLength(1);
  });
});
