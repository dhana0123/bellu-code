import type { PartView } from "../parts";

type ToolPart = Extract<PartView, { kind: "tool" }>;
export function failedCount(parts: ToolPart[]): number {
  return parts.filter((p) => p.status === "error").length;
}

const EXPLORATION_NAME: Record<string, string> = { glob: "search", grep: "search", websearch: "search", seek: "search", webfetch: "fetch" };
const PLURAL: Record<string, string> = { search: "searches", fetch: "fetches" };

/** "Explored: 2 reads, 1 search" or "Exploring: ..." while any tool is pending or running. Counts keep first-appearance order. */
export function explorationLabel(tools: readonly { tool: string; status: string }[]): string {
  const counts = new Map<string, number>();
  for (const t of tools) {
    const name = EXPLORATION_NAME[t.tool] ?? t.tool;
    counts.set(name, (counts.get(name) ?? 0) + 1);
  }
  const active = tools.some((t) => t.status === "pending" || t.status === "running");
  const body = [...counts].map(([name, n]) => `${n} ${n === 1 ? name : (PLURAL[name] ?? `${name}s`)}`).join(", ");
  return `${active ? "Exploring" : "Explored"}: ${body}`;
}
