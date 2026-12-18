import type { Worktree } from "@bellucode/client";

/** The worktree a session works in, from the project's list; undefined in the project folder. */
export function worktreeOf(list: readonly Worktree[], directory: string | undefined): Worktree | undefined {
  if (!directory) return undefined;
  return list.find((w) => w.directory === directory);
}

/** A branch name suggested from a session title: lower case, words joined by dashes. */
export function branchFromTitle(title: string | undefined): string {
  const words = (title ?? "")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, " ")
    .trim()
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 5);
  return words.length > 0 ? `bellu/${words.join("-")}` : "bellu/work";
}

/** Why a branch name would be refused, or null. Mirrors the server's check closely enough for a form. */
export function branchProblem(branch: string): string | null {
  const b = branch.trim();
  if (!b) return "Enter a branch name";
  if (/\s/.test(b)) return "Branch names cannot contain spaces";
  if (/\.\.|[~^:?*[\\]|@\{|\/\/|^[-/.]|[/.]$|\.lock$/.test(b)) return "That is not a valid branch name";
  return null;
}

/** The last folder of a path, for a compact label. */
export function folderName(dir: string): string {
  const parts = dir.split(/[\\/]/).filter(Boolean);
  return parts[parts.length - 1] ?? dir;
}
