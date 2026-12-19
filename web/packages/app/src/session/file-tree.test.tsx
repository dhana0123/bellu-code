import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ancestors, FileTree } from "./file-tree";
import { crumbs } from "./files-panel";
import { previewOf } from "../customize/page";

afterEach(cleanup);

const tree: Record<string, { name: string; path: string; dir: boolean }[]> = {
  "": [
    { name: "docs", path: "docs", dir: true },
    { name: "README.md", path: "README.md", dir: false },
  ],
  docs: [{ name: "guide.md", path: "docs/guide.md", dir: false }],
};
const list = vi.fn(async (p: string) => ({ entries: tree[p] ?? [], truncated: false }));

describe("FileTree", () => {
  it("lists the root, opens folders on click and opens files", async () => {
    const onOpen = vi.fn();
    render(() => <FileTree list={list} onOpen={onOpen} />);
    await screen.findByText("README.md");
    expect(screen.queryByText("guide.md")).toBeNull();
    fireEvent.click(screen.getByText("docs"));
    await screen.findByText("guide.md");
    expect(list).toHaveBeenCalledWith("docs");
    fireEvent.click(screen.getByText("guide.md"));
    expect(onOpen).toHaveBeenCalledWith("docs/guide.md");
    fireEvent.click(screen.getByText("docs"));
    await waitFor(() => expect(screen.queryByText("guide.md")).toBeNull());
  });
  it("reveals and marks the selected file", async () => {
    render(() => <FileTree list={list} selected="docs/guide.md" onOpen={() => {}} />);
    const row = await screen.findByText("guide.md");
    expect(row.closest('[role="treeitem"]')?.getAttribute("aria-selected")).toBe("true");
  });
  it("shows a folder that fails to load as an alert", async () => {
    render(() => <FileTree list={async () => Promise.reject(new Error("denied"))} onOpen={() => {}} />);
    expect((await screen.findByRole("alert")).textContent).toContain("denied");
  });
  it("splits paths", () => {
    expect(ancestors("a/b/c.txt")).toEqual(["a", "a/b"]);
    expect(crumbs("/home/u/.claude/skills/x/SKILL.md")).toEqual(["home", "u", ".claude", "skills", "x", "SKILL.md"]);
  });
});

describe("previewOf", () => {
  it("shows a skill's body with its path and an error as plain text", () => {
    const skill = { name: "s", description: "d", source: "global", enabled: true, path: "/h/s/SKILL.md", content: "# S" };
    expect(previewOf({ kind: "skills", key: "k", name: "s", scope: "User", skill })).toEqual({ title: "s", path: "/h/s/SKILL.md", body: "# S", skill: "s" });
    expect(previewOf({ kind: "skills", key: "e", name: "x", scope: "Needs attention", error: "Error parsing skill: y", description: "/p/x/SKILL.md" }).plain).toBe(true);
    expect(previewOf({ kind: "subagents", key: "a", name: "explore", scope: "Built-in", description: "Reads code" }).body).toContain("Reads code");
  });
});
