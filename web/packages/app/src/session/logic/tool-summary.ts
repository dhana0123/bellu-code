import type { PartView } from "../parts";

export type ToolClass = "explored" | "run";
type ToolPart = Extract<PartView, { kind: "tool" }>;

const READ_TOOLS = new Set(["read"]);
const SEARCH_TOOLS = new Set(["list", "glob", "grep", "webfetch", "websearch", "seek"]);

export function classify(toolName: string): ToolClass {
  return READ_TOOLS.has(toolName) || SEARCH_TOOLS.has(toolName) ? "explored" : "run";
}

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

/** "Explored 2 files, 3 searches · Ran 14 tools". Empty segments are omitted. */
export function summarize(parts: ToolPart[]): string {
  let files = 0;
  let searches = 0;
  let runs = 0;
  for (const p of parts) {
    if (READ_TOOLS.has(p.tool)) files++;
    else if (SEARCH_TOOLS.has(p.tool)) searches++;
    else runs++;
  }
  const segments: string[] = [];
  const explored: string[] = [];
  if (files > 0) explored.push(plural(files, "file", "files"));
  if (searches > 0) explored.push(plural(searches, "search", "searches"));
  if (explored.length > 0) segments.push(`Explored ${explored.join(", ")}`);
  if (runs > 0) segments.push(`Ran ${plural(runs, "tool", "tools")}`);
  return segments.join(" · ");
}

export function failedCount(parts: ToolPart[]): number {
  return parts.filter((p) => p.status === "error").length;
}
