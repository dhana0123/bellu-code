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

/**
 * One displayed diff line. For lines built by `editToInlineDiff`, `writeToInlineDiff` and
 * `patchToolToInlineDiffs`, `text` is the line content without the +/-/space marker (the `kind`
 * carries it); `hunk` and `meta` lines keep their full header text.
 */
export type DiffLine = { kind: PatchLineKind; text: string; oldLine?: number; newLine?: number };

function contentLines(s: string): string[] {
  if (s === "") return [];
  const lines = s.replace(/\r\n/g, "\n").split("\n");
  if (lines[lines.length - 1] === "") lines.pop();
  return lines;
}

/** Inline diff of an `edit` call: every old line removed, then every new line added. */
export function editToInlineDiff(oldString: string, newString: string): DiffLine[] {
  return [
    ...contentLines(oldString).map((text): DiffLine => ({ kind: "del", text })),
    ...contentLines(newString).map((text): DiffLine => ({ kind: "add", text })),
  ];
}

/** Inline diff of a `write` call without a metadata diff: every line added, numbered from 1. */
export function writeToInlineDiff(content: string): DiffLine[] {
  return contentLines(content).map((text, i): DiffLine => ({ kind: "add", text, newLine: i + 1 }));
}

export type PatchSection = { path: string; action: "add" | "update" | "delete"; lines: DiffLine[] };

/**
 * Parses the `patch` tool grammar (`*** Begin Patch` ... `*** End Patch` with Add/Update/Delete File
 * sections, `*** Move to:`, `@@` markers and `*** End of File`) for display only. Forgiving: a missing
 * Begin/End marker or an unknown line never throws. Update sections with a `*** Move to:` use the
 * destination as path and start with a meta line naming the source.
 */
export function patchToolToInlineDiffs(patchText: string): PatchSection[] {
  const out: PatchSection[] = [];
  let cur: PatchSection | undefined;
  for (const raw of patchText.replace(/\r\n/g, "\n").split("\n")) {
    const line = raw.replace(/[ \t]+$/, "");
    if (line === "*** Begin Patch") continue;
    if (line === "*** End Patch") break;
    const header = /^\*\*\* (Add|Update|Delete) File: (.*)$/.exec(line);
    if (header) {
      cur = { path: header[2]!.trim(), action: header[1]!.toLowerCase() as PatchSection["action"], lines: [] };
      out.push(cur);
      continue;
    }
    if (!cur) continue;
    if (line === "*** End of File") continue;
    if (cur.action === "update" && (line === "*** Move to:" || line.startsWith("*** Move to: "))) {
      const dest = line.slice("*** Move to:".length).trim();
      if (dest) {
        cur.lines.push({ kind: "meta", text: `renamed from ${cur.path}` });
        cur.path = dest;
      }
      continue;
    }
    if (cur.action === "delete") continue;
    if (cur.action === "add") {
      if (raw.startsWith("+")) cur.lines.push({ kind: "add", text: raw.slice(1) });
      continue;
    }
    if (line === "@@" || line.startsWith("@@ ")) cur.lines.push({ kind: "hunk", text: line });
    else if (raw.startsWith("+")) cur.lines.push({ kind: "add", text: raw.slice(1) });
    else if (raw.startsWith("-")) cur.lines.push({ kind: "del", text: raw.slice(1) });
    else cur.lines.push({ kind: "ctx", text: raw.startsWith(" ") ? raw.slice(1) : raw });
  }
  for (const s of out) {
    if (s.action === "add") s.lines.forEach((l, i) => (l.newLine = i + 1));
    else if (s.action === "delete") s.lines.length = 0;
  }
  return out;
}

const HUNK_RE = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/;

/**
 * Fills `oldLine`/`newLine` from unified hunk headers (`@@ -a,b +c,d @@`). Context lines get both,
 * deletions only `oldLine`, additions only `newLine`. Hunk and meta lines never get numbers, and lines
 * before the first parseable hunk header stay unnumbered. Returns new objects.
 */
export function withLineNumbers(lines: readonly DiffLine[]): DiffLine[] {
  let oldN: number | undefined;
  let newN: number | undefined;
  return lines.map((l): DiffLine => {
    const rest: DiffLine = { kind: l.kind, text: l.text };
    if (l.kind === "hunk") {
      const m = HUNK_RE.exec(l.text);
      oldN = m ? Number(m[1]) : undefined;
      newN = m ? Number(m[2]) : undefined;
      return rest;
    }
    if (l.kind === "meta" || oldN === undefined || newN === undefined) return rest;
    if (l.kind === "add") return { ...rest, newLine: newN++ };
    if (l.kind === "del") return { ...rest, oldLine: oldN++ };
    return { ...rest, oldLine: oldN++, newLine: newN++ };
  });
}
/** Parsed unified-diff lines with the +/-/space marker moved out of `text` and line numbers filled in. */
export function patchToViewLines(patch: string): DiffLine[] {
  const lines = patchLines(patch).map((l): DiffLine => {
    if (l.kind === "add" || l.kind === "del") return { kind: l.kind, text: l.text.slice(1) };
    if (l.kind === "ctx") return { kind: "ctx", text: l.text.startsWith(" ") ? l.text.slice(1) : l.text };
    return l;
  });
  return withLineNumbers(lines);
}
