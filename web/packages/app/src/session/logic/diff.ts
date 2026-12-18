import type { FileChange, Revert } from "@bellucode/client";

/** Totals over a list of file changes. */
export function diffTotals<T extends Pick<FileChange, "additions" | "deletions">>(files: readonly T[]): { files: number; additions: number; deletions: number } {
  let additions = 0;
  let deletions = 0;
  for (const f of files) {
    additions += f.additions;
    deletions += f.deletions;
  }
  return { files: files.length, additions, deletions };
}

/** One-letter mark of a change status: A added, D deleted, M modified. */
export function statusMark(status: string): "A" | "D" | "M" {
  if (status === "added") return "A";
  if (status === "deleted") return "D";
  return "M";
}

export type PatchLineKind = "add" | "del" | "hunk" | "meta" | "ctx";

/** Classifies the lines of a unified diff for display. */
export function patchLines(patch: string): { kind: PatchLineKind; text: string }[] {
  const out: { kind: PatchLineKind; text: string }[] = [];
  for (const text of patch.split("\n")) {
    if (text === "" && out.length > 0 && out[out.length - 1]!.text === "") continue;
    let kind: PatchLineKind = "ctx";
    if (text.startsWith("@@")) kind = "hunk";
    else if (text.startsWith("+++") || text.startsWith("---") || text.startsWith("diff ") || text.startsWith("index ")) kind = "meta";
    else if (text.startsWith("+")) kind = "add";
    else if (text.startsWith("-")) kind = "del";
    out.push({ kind, text });
  }
  while (out.length > 0 && out[out.length - 1]!.text === "") out.pop();
  return out;
}

/** Banner text for a staged revert: which files were restored, or that files were not changed. */
export function revertSummary(revert: Revert): string {
  if (!revert.tracked) return "Messages undone. Files were not changed.";
  const files = revert.files ?? [];
  if (files.length === 0) return "Messages undone. No files needed restoring.";
  const t = diffTotals(files);
  return `Messages undone. Restored ${t.files} ${t.files === 1 ? "file" : "files"} (+${t.additions} −${t.deletions}).`;
}
