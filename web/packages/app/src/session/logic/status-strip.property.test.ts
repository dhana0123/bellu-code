import type { Part } from "@bellucode/client";
import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { latestTodos, runningSubagents, todoCounts } from "./status-strip";

const tool = (id: string, name: string, status: string, metadata?: Record<string, unknown>): Part =>
  ({ id, message_id: "m", ordinal: 0, type: "tool", session_id: "s", time_created: 1, time_updated: 1, data: { tool: name, status, input: {}, ...(metadata ? { metadata } : {}) } }) as unknown as Part;

const status = fc.constantFrom("completed", "in_progress", "pending", "cancelled");
const todo = fc.record({ content: fc.string({ maxLength: 8 }), status });
const sub = fc.constantFrom("pending", "running", "completed", "error");

describe("status strip properties", () => {
  it("Property 52: Todo and subagent summaries are exact filters of their source lists", () => {
    // Feature: skills-mcp-context-composer-parity, Property 52: Todo and subagent summaries are exact filters of their source lists
    // Validates: Requirements 28.1, 28.2, 28.5
    fc.assert(
      fc.property(fc.array(todo, { maxLength: 20 }), fc.array(sub, { maxLength: 20 }), (todos, statuses) => {
        const c = todoCounts(todos);
        expect(c.total).toBe(todos.length);
        expect(c.done).toBe(todos.filter((t) => t.status === "completed").length);
        expect(c.active).toEqual(todos.find((t) => t.status === "in_progress"));
        const parts = [tool("t", "todo", "completed", { todos }), ...statuses.map((s, i) => tool(`p${i}`, "subagent", s, { session_id: `c${i}` }))];
        expect(latestTodos(parts)).toEqual(todos);
        const expected = statuses.flatMap((s, i) => (s === "running" ? [`p${i}`] : []));
        const got = runningSubagents(parts);
        expect(got.map((r) => r.partId)).toEqual(expected);
        expect(got.map((r) => r.sessionId)).toEqual(expected.map((id) => `c${id.slice(1)}`));
      }),
      { numRuns: 200 },
    );
  });
});
