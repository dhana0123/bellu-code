import { describe, expect, it } from "vitest";
import { diffTotals, editToInlineDiff, patchLines, patchToolToInlineDiffs, revertSummary, statusMark, withLineNumbers, writeToInlineDiff } from "./diff";

describe("diff helpers", () => {
  it("sums file changes", () => {
    expect(diffTotals([
      { path: "a", status: "modified", additions: 2, deletions: 1 },
      { path: "b", status: "added", additions: 5, deletions: 0 },
    ])).toEqual({ files: 2, additions: 7, deletions: 1 });
  });
  it("marks statuses", () => {
    expect([statusMark("added"), statusMark("deleted"), statusMark("modified")]).toEqual(["A", "D", "M"]);
  });
  it("classifies patch lines", () => {
    const kinds = patchLines("diff --git a/x b/x\n--- a/x\n+++ b/x\n@@ -1 +1 @@\n-old\n+new\n same\n").map((l) => l.kind);
    expect(kinds).toEqual(["meta", "meta", "meta", "hunk", "del", "add", "ctx"]);
  });
  it("summarizes a staged revert", () => {
    expect(revertSummary({ message_id: "m", tracked: false, files: null })).toBe("Messages undone. Files were not changed.");
    expect(revertSummary({ message_id: "m", tracked: true, files: [] })).toBe("Messages undone. No files needed restoring.");
    expect(
      revertSummary({ message_id: "m", tracked: true, files: [{ path: "a", status: "modified", additions: 3, deletions: 1 }] }),
    ).toBe("Messages undone. Restored 1 file (+3 −1).");
  });
});

describe("inline diffs", () => {
  it("shows a write as all added, numbered from 1", () => {
    expect(writeToInlineDiff("a\nb\n")).toEqual([
      { kind: "add", text: "a", newLine: 1 },
      { kind: "add", text: "b", newLine: 2 },
    ]);
    expect(writeToInlineDiff("")).toEqual([]);
  });
  it("numbers a metadata diff of a write from its hunk header", () => {
    const lines = withLineNumbers(patchLines("--- a/x\n+++ b/x\n@@ -3,2 +3,2 @@\n same\n-old\n+new").map((l) => ({ ...l, text: l.text })));
    expect(lines.map((l) => [l.kind, l.oldLine, l.newLine])).toEqual([
      ["meta", undefined, undefined],
      ["meta", undefined, undefined],
      ["hunk", undefined, undefined],
      ["ctx", 3, 3],
      ["del", 4, undefined],
      ["add", undefined, 4],
    ]);
  });
  it("builds an edit from old and new strings", () => {
    expect(editToInlineDiff("a\nb", "c\n")).toEqual([
      { kind: "del", text: "a" },
      { kind: "del", text: "b" },
      { kind: "add", text: "c" },
    ]);
  });
  it("parses add, update and delete patch sections", () => {
    const text = "*** Begin Patch\n*** Add File: hello.txt\n+Hello\n+World\n*** Update File: src/app.py\n*** Move to: src/main.py\n@@ def greet():\n ctx\n-old\n+new\n*** End of File\n*** Delete File: old.txt\n*** End Patch";
    const s = patchToolToInlineDiffs(text);
    expect(s.map((x) => [x.path, x.action])).toEqual([["hello.txt", "add"], ["src/main.py", "update"], ["old.txt", "delete"]]);
    expect(s[0]!.lines).toEqual([{ kind: "add", text: "Hello", newLine: 1 }, { kind: "add", text: "World", newLine: 2 }]);
    expect(s[1]!.lines.map((l) => l.kind)).toEqual(["meta", "hunk", "ctx", "del", "add"]);
    expect(s[2]!.lines).toEqual([]);
  });
  it("does not throw on garbage", () => {
    expect(patchToolToInlineDiffs("nonsense")).toEqual([]);
  });
  it("keeps line numbers strictly increasing and off hunk/meta lines", () => {
    const lines = withLineNumbers([
      { kind: "hunk", text: "@@ -10,3 +20,3 @@" },
      { kind: "ctx", text: "a" }, { kind: "del", text: "b" }, { kind: "del", text: "c" },
      { kind: "add", text: "d" }, { kind: "ctx", text: "e" }, { kind: "meta", text: "\\ No newline" },
    ]);
    const olds = lines.map((l) => l.oldLine).filter((n) => n !== undefined) as number[];
    const news = lines.map((l) => l.newLine).filter((n) => n !== undefined) as number[];
    expect(olds).toEqual([10, 11, 12, 13]);
    expect(news).toEqual([20, 21, 22]);
    expect(lines[0]!.oldLine).toBeUndefined();
    expect(lines[6]!.newLine).toBeUndefined();
  });
});
