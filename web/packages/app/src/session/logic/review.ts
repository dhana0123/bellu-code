import type { SessionDiff } from "@bellucode/client";

/** Longest comment text accepted (Req 16.15). */
export const MAX_COMMENT_LENGTH = 2000;

export interface ReviewComment {
  path: string;
  side: "old" | "new";
  line: number;
  /** Text of the commented line, without the diff marker. */
  lineText: string;
  text: string;
  outdated?: boolean;
}

/** Trims the comment text and caps it at MAX_COMMENT_LENGTH. */
export function clampCommentText(text: string): string {
  return text.trim().slice(0, MAX_COMMENT_LENGTH);
}

/** Builds the single prompt that lists every comment, grouped by file and ordered by line. */
export function formatReviewPrompt(comments: ReviewComment[]): string {
  const files = new Map<string, ReviewComment[]>();
  for (const c of comments) {
    const list = files.get(c.path);
    if (list) list.push(c);
    else files.set(c.path, [c]);
  }
  const out: string[] = ["Please address these review comments on my changes.", ""];
  for (const [path, list] of [...files].sort((a, b) => (a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0))) {
    out.push(`## ${path}`);
    const sorted = list
      .map((c, i) => ({ c, i }))
      .sort((a, b) => a.c.line - b.c.line || (a.c.side === b.c.side ? 0 : a.c.side === "old" ? -1 : 1) || a.i - b.i);
    for (const { c } of sorted) {
      out.push("", `Line ${c.line}${c.side === "old" ? " (removed side)" : ""}:`);
      for (const l of c.lineText.split("\n")) out.push(`> ${l}`);
      out.push(c.text);
    }
    out.push("");
  }
  return out.join("\n").trimEnd();
}

type Seen = { old: Map<number, string>; new: Map<number, string> };

function indexPatch(patch: string): Seen {
  const seen: Seen = { old: new Map(), new: new Map() };
  let o = 0;
  let n = 0;
  let inHunk = false;
  for (const raw of patch.split("\n")) {
    const m = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/.exec(raw);
    if (m) {
      o = Number(m[1]);
      n = Number(m[2]);
      inHunk = true;
      continue;
    }
    if (!inHunk || raw.startsWith("\\")) continue;
    if (raw.startsWith("diff ")) {
      inHunk = false;
      continue;
    }
    const text = raw.slice(1);
    if (raw.startsWith("+")) seen.new.set(n++, text);
    else if (raw.startsWith("-")) seen.old.set(o++, text);
    else {
      seen.old.set(o++, text);
      seen.new.set(n++, text);
    }
  }
  return seen;
}

/** Marks comments whose line is no longer in the diff (Req 16.11). Comments are never dropped. */
export function reconcileOutdated(comments: ReviewComment[], diff: SessionDiff): ReviewComment[] {
  const byPath = new Map<string, Seen>();
  for (const f of diff.files ?? []) byPath.set(f.path, indexPatch(f.patch ?? ""));
  return comments.map((c) => {
    const text = byPath.get(c.path)?.[c.side].get(c.line);
    const outdated = text === undefined || text !== c.lineText;
    if (outdated) return c.outdated ? c : { ...c, outdated: true };
    if (!c.outdated) return c;
    const rest = { ...c };
    delete rest.outdated;
    return rest;
  });
}
