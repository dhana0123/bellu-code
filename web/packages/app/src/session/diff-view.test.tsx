import { cleanup, fireEvent, render } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { DiffView } from "./diff-view";
import type { DiffLine } from "./logic/diff";
import { MAX_COMMENT_LENGTH, type ReviewComment } from "./logic/review";

afterEach(cleanup);

const lines: DiffLine[] = [
  { kind: "hunk", text: "@@ -3,2 +3,2 @@" },
  { kind: "ctx", text: "keep", oldLine: 3, newLine: 3 },
  { kind: "del", text: "old", oldLine: 4 },
  { kind: "add", text: "new", newLine: 4 },
];

describe("DiffView", () => {
  it("renders old and new line numbers in gutters", () => {
    const { container } = render(() => <DiffView lines={lines} />);
    const rows = container.querySelectorAll("[data-diff-line]");
    const gutters = (i: number) => [...rows[i]!.querySelectorAll("[data-gutter]")].map((g) => g.textContent);
    expect(gutters(0)).toEqual(["", ""]);
    expect(gutters(1)).toEqual(["3", "3"]);
    expect(gutters(2)).toEqual(["4", ""]);
    expect(gutters(3)).toEqual(["", "4"]);
  });

  it("prefixes add/del/ctx lines with +, - and a space and styles them with tokens", () => {
    const { container } = render(() => <DiffView lines={lines} />);
    const row = (k: string) => container.querySelector(`[data-diff-line="${k}"]`)!;
    expect(row("add").querySelector("[data-diff-text]")!.textContent).toBe("+new");
    expect(row("del").querySelector("[data-diff-text]")!.textContent).toBe("-old");
    expect(row("ctx").querySelector("[data-diff-text]")!.textContent).toBe(" keep");
    expect(row("add").className).toContain("bg-success/10");
    expect(row("del").className).toContain("bg-danger/10");
    expect(row("ctx").className).toContain("text-muted-foreground");
    expect(row("hunk").querySelector("[data-diff-text]")!.textContent).toBe("@@ -3,2 +3,2 @@");
  });
});

describe("DiffView review mode", () => {
  const base: ReviewComment = { path: "a.ts", side: "new", line: 4, lineText: "new", text: "fix this" };
  const open = (container: HTMLElement, label: string) => {
    fireEvent.click(container.querySelector(`[aria-label="${label}"]`)!);
    return container.querySelector("textarea") as HTMLTextAreaElement;
  };
  const type = (ta: HTMLTextAreaElement, v: string) => {
    ta.value = v;
    fireEvent.input(ta);
  };
  it("has no comment controls outside review mode and keyboard-reachable buttons inside it", () => {
    const off = render(() => <DiffView lines={lines} path="a.ts" />);
    expect(off.container.querySelector("[data-comment-add]")).toBeNull();
    cleanup();
    const { container } = render(() => <DiffView lines={lines} path="a.ts" reviewMode />);
    const btns = [...container.querySelectorAll<HTMLButtonElement>("[data-comment-add]")];
    expect(btns).toHaveLength(3);
    for (const b of btns) {
      expect(b.tabIndex).toBeGreaterThanOrEqual(0);
      expect(b.disabled).toBe(false);
      expect(b.getAttribute("aria-label")).toMatch(/^Comment on /);
    }
  });
  it("adds a comment with path, side, line and marker-less line text, focusing the field", async () => {
    const onComment = vi.fn();
    const { container } = render(() => <DiffView lines={lines} path="a.ts" reviewMode onComment={onComment} />);
    const ta = open(container, "Comment on old line 4");
    await Promise.resolve();
    expect(document.activeElement).toBe(ta);
    type(ta, "  why removed?  ");
    fireEvent.click(container.querySelector("[data-comment-save]")!);
    expect(onComment).toHaveBeenCalledWith([{ path: "a.ts", side: "old", line: 4, lineText: "old", text: "why removed?" }]);
  });
  it("does not save empty text", () => {
    const onComment = vi.fn();
    const { container } = render(() => <DiffView lines={lines} path="a.ts" reviewMode onComment={onComment} />);
    const ta = open(container, "Comment on new line 4");
    type(ta, "   ");
    fireEvent.keyDown(ta, { key: "Enter" });
    expect(onComment).not.toHaveBeenCalled();
  });
  it("caps comment text at 2000 characters", () => {
    const onComment = vi.fn();
    const { container } = render(() => <DiffView lines={lines} path="a.ts" reviewMode onComment={onComment} />);
    const ta = open(container, "Comment on new line 4");
    type(ta, "x".repeat(2500));
    fireEvent.keyDown(ta, { key: "Enter" });
    expect(onComment.mock.calls[0]![0][0].text).toHaveLength(MAX_COMMENT_LENGTH);
  });
  it("renders existing comments with an outdated mark, edits and deletes them", () => {
    const onComment = vi.fn();
    const other: ReviewComment = { ...base, path: "b.ts" };
    const comments = [{ ...base, outdated: true }, other];
    const { container } = render(() => <DiffView lines={lines} path="a.ts" reviewMode comments={comments} onComment={onComment} />);
    expect(container.querySelectorAll("[data-review-comment]")).toHaveLength(1);
    expect(container.querySelector("[data-outdated]")).not.toBeNull();
    fireEvent.click(container.querySelector("[data-comment-edit]")!);
    const ta = container.querySelector("textarea") as HTMLTextAreaElement;
    expect(ta.value).toBe("fix this");
    type(ta, "better");
    fireEvent.click(container.querySelector("[data-comment-save]")!);
    expect(onComment).toHaveBeenLastCalledWith([{ ...base, outdated: true, text: "better" }, other]);
    fireEvent.click(container.querySelector("[data-comment-delete]")!);
    expect(onComment).toHaveBeenLastCalledWith([other]);
  });
});
