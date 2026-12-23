import type { Part } from "@bellucode/client";
import { describe, expect, it } from "vitest";
import { activityText, latestTodos, todoCounts } from "./status-strip";

const tool = (id: string, name: string, status: string, metadata?: Record<string, unknown>): Part =>
  ({ id, message_id: "m", ordinal: 0, type: "tool", session_id: "s", time_created: 1, time_updated: 1, data: { tool: name, status, input: {}, ...(metadata ? { metadata } : {}) } }) as unknown as Part;

describe("status strip", () => {
  it("uses the newest todo list", () => {
    const parts = [tool("a", "todo", "completed", { todos: [{ content: "x", status: "pending" }] }), tool("b", "todo", "completed", { todos: [] })];
    expect(latestTodos(parts)).toEqual([]);
    expect(latestTodos([])).toEqual([]);
  });
  it("counts and reports the active item", () => {
    const c = todoCounts([{ content: "a", status: "completed" }, { content: "b", status: "in_progress" }]);
    expect(c).toEqual({ done: 1, total: 2, active: { content: "b", status: "in_progress" } });
    expect(todoCounts([]).total).toBe(0);
  });
  it("names the activity", () => {
    expect(activityText(undefined, false)).toBe("");
    expect(activityText(undefined, true)).toBe("Thinking");
    expect(activityText(undefined, true, [tool("a", "shell", "running")])).toBe("Running shell");
    expect(activityText(undefined, true, [tool("a", "read", "running")])).toBe("Reading");
    expect(activityText({ preparing: [{ partId: "p", messageId: "m", callId: "c", tool: "edit", input: "" }] }, true)).toBe("Editing");
  });
  it("names what the tool works on and what the model is doing", () => {
    const withInput = (name: string, input: unknown): Part =>
      ({ ...tool("x", name, "running"), data: { tool: name, status: "running", input } }) as unknown as Part;
    expect(activityText(undefined, true, [withInput("read", { path: "src/a.go" })])).toBe("Reading src/a.go");
    expect(activityText(undefined, true, [withInput("shell", { command: "npm test\nmore" })])).toBe("Running npm test");
    expect(activityText(undefined, true, [withInput("mcp_x", { query: "foo" })])).toBe("mcp_x foo");
    const text = { id: "t", message_id: "m", ordinal: 1, type: "text", session_id: "s", time_created: 1, time_updated: 1, data: { text: "hi" } } as unknown as Part;
    expect(activityText(undefined, true, [text])).toBe("Writing");
    expect(activityText(undefined, true, [tool("a", "read", "completed")])).toBe("Thinking");
  });
});
