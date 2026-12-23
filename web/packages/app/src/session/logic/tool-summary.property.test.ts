import fc from "fast-check";
import { describe, expect, it } from "vitest";
import type { PartView } from "../parts";
import { classify, failedCount, summarize } from "./tool-summary";

type ToolView = Extract<PartView, { kind: "tool" }>;
// Tool names the timeline knows (the former GROUPABLE and STANDALONE lists; grouping is now decided by Timeline_Detail).
const known = ["read", "list", "glob", "grep", "webfetch", "websearch", "seek", "shell", "worktree", "schedule", "skill", "codemode", "write", "edit", "patch", "subagent", "task", "question", "artifact", "todo"];
const toolName = fc.oneof(fc.constantFrom(...known), fc.string({ maxLength: 12 }), fc.string({ maxLength: 8 }).map((s) => `mcp_${s}`));
const tool = fc.record({ name: toolName, status: fc.constantFrom("pending", "running", "completed", "error") }).map(
  ({ name, status }): ToolView => ({ kind: "tool", id: `${name}-${status}`, tool: name, status, input: "" }) as ToolView,
);

describe("tool-summary properties", () => {
  it("Property 6: Tool-group classification is exhaustive and exclusive", () => {
    // Feature: chat-timeline-parity, Property 6: Tool-group classification is exhaustive and exclusive
    // Validates: Requirements 3.2, 3.4
    fc.assert(
      fc.property(toolName, (name) => {
        const c = classify(name);
        expect(["explored", "run"]).toContain(c);
        expect(classify(name)).toBe(c);
      }),
      { numRuns: 200 },
    );
  });

  it("Property 7: Tool summary counts match the input", () => {
    // Feature: chat-timeline-parity, Property 7: Tool summary counts match the input
    // Validates: Requirements 3.4, 3.5, 3.8
    fc.assert(
      fc.property(fc.array(tool, { minLength: 2, maxLength: 30 }), (parts) => {
        const runs = parts.filter((p) => classify(p.tool) === "run").length;
        const summary = summarize(parts);
        if (runs > 0) expect(summary).toContain(`Ran ${runs} ${runs === 1 ? "tool" : "tools"}`);
        else expect(summary).not.toContain("Ran");
        expect(failedCount(parts)).toBe(parts.filter((p) => p.status === "error").length);
      }),
      { numRuns: 200 },
    );
  });
});
