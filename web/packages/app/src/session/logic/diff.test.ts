import { describe, expect, it } from "vitest";
import { diffTotals, patchLines, revertSummary, statusMark } from "./diff";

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
