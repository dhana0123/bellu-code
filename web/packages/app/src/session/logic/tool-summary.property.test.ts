import fc from "fast-check";
import { describe, expect, it } from "vitest";
import type { PartView } from "../parts";
import { explorationLabel, failedCount } from "./tool-summary";

type ToolView = Extract<PartView, { kind: "tool" }>;
// Tool names the timeline knows (the former GROUPABLE and STANDALONE lists; grouping is now decided by Timeline_Detail).
const known = ["read", "list", "glob", "grep", "webfetch", "websearch", "seek", "shell", "worktree", "schedule", "skill", "codemode", "write", "edit", "patch", "subagent", "task", "question", "artifact", "todo"];
const toolName = fc.oneof(fc.constantFrom(...known), fc.string({ maxLength: 12 }), fc.string({ maxLength: 8 }).map((s) => `mcp_${s}`));
const tool = fc.record({ name: toolName, status: fc.constantFrom("pending", "running", "completed", "error") }).map(
  ({ name, status }): ToolView => ({ kind: "tool", id: `${name}-${status}`, tool: name, status, input: "" }) as ToolView,
);

describe("tool-summary properties", () => {
  it("failedCount matches the failed tools", () => {
    fc.assert(
      fc.property(fc.array(tool, { maxLength: 30 }), (parts) => {
        expect(failedCount(parts)).toBe(parts.filter((p) => p.status === "error").length);
      }),
      { numRuns: 100 },
    );
  });
  it("Property 11: Exploration label", () => {
    // Feature: timeline-opencode-layout, Property 11: Exploration label
    // **Validates: Requirements 5.5, 5.6, 5.7, 5.8**
    const explo = fc.record({
      tool: fc.constantFrom("read", "glob", "grep", "webfetch", "websearch", "list", "seek"),
      status: fc.constantFrom("pending", "running", "completed", "error"),
    });
    const bucket = (t: string) => (t === "read" ? "read" : t === "webfetch" ? "fetch" : t === "list" ? "list" : "search");
    fc.assert(
      fc.property(fc.array(explo, { minLength: 1, maxLength: 20 }), (tools) => {
        const label = explorationLabel(tools);
        const running = tools.some((t) => t.status === "pending" || t.status === "running");
        expect(label.startsWith(running ? "Exploring: " : "Explored: ")).toBe(true);
        const model = new Map<string, number>();
        for (const t of tools) model.set(bucket(t.tool), (model.get(bucket(t.tool)) ?? 0) + 1);
        const plural = (n: string) => (n === "search" ? "searches" : n === "fetch" ? "fetches" : `${n}s`);
        const expected = [...model].map(([n, c]) => `${c} ${c === 1 ? n : plural(n)}`).join(", ");
        expect(label.slice(label.indexOf(": ") + 2)).toBe(expected);
      }),
      { numRuns: 200 },
    );
  });
});
