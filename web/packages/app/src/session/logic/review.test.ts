import { beforeEach, describe, expect, it } from "vitest";
import type { SessionDiff } from "@bellucode/client";
import { clampCommentText, formatReviewPrompt, reconcileOutdated, type ReviewComment } from "./review";
import { createSessionStorageSignal } from "./storage";

const c = (path: string, line: number, text = "t", side: "old" | "new" = "new", lineText = "x"): ReviewComment => ({ path, side, line, lineText, text });

describe("formatReviewPrompt", () => {
  it("groups by file and orders by line", () => {
    const out = formatReviewPrompt([c("b.ts", 1, "B1"), c("a.ts", 9, "A9"), c("a.ts", 2, "A2")]);
    expect(out.indexOf("## a.ts")).toBeLessThan(out.indexOf("## b.ts"));
    expect(out.indexOf("A2")).toBeLessThan(out.indexOf("A9"));
    expect(out).toContain("> x");
  });
});

describe("clampCommentText", () => {
  it("caps at 2000 characters", () => expect(clampCommentText("a".repeat(2500))).toHaveLength(2000));
});

describe("reconcileOutdated", () => {
  const diff: SessionDiff = {
    mode: "git",
    files: [{ path: "a.ts", status: "modified", additions: 1, deletions: 1, patch: "diff --git a/a.ts b/a.ts\n--- a/a.ts\n+++ b/a.ts\n@@ -1,2 +1,2 @@\n keep\n-old\n+new\n" }],
  };
  it("keeps present lines and marks missing ones", () => {
    const res = reconcileOutdated([c("a.ts", 2, "k", "new", "new"), c("a.ts", 2, "k", "old", "old"), c("a.ts", 7), c("gone.ts", 1)], diff);
    expect(res.map((r) => !!r.outdated)).toEqual([false, false, true, true]);
  });
  it("clears the mark when the line returns", () => {
    expect(reconcileOutdated([{ ...c("a.ts", 1, "k", "new", "keep"), outdated: true }], diff)[0]!.outdated).toBeUndefined();
  });
});

describe("createSessionStorageSignal", () => {
  beforeEach(() => sessionStorage.clear());
  it("persists across re-creation", () => {
    const [, set] = createSessionStorageSignal<string[]>("s1", []);
    set(["a"]);
    expect(createSessionStorageSignal<string[]>("s1", [])[0]()).toEqual(["a"]);
  });
});
