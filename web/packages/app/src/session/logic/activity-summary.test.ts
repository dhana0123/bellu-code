import type { Part } from "@bellucode/client";
import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { activitySummary, busyLabel, summarizeActivity } from "./activity-summary";

let n = 0;
const part = (type: string, data: unknown): Part => ({ id: `p${++n}`, message_id: "m", session_id: "s", ordinal: n, time_created: 0, time_updated: 0, type, data });
const tool = (name: string, status = "completed") => part("tool", { tool: name, status });
const thought = (text: string, done = true) => part("reasoning", { text, ...(done ? { time_end: 2 } : {}) });
const item = (p: Part, closed = false) => ({ part: p, closed, streaming: false });

describe("busyLabel", () => {
  it("labels reasoning, shell, pending and other tools", () => {
    expect(busyLabel(thought("x", false))).toBe("Thinking…");
    for (const t of ["shell", "execute", "bash"]) expect(busyLabel(tool(t, "running"))).toBe("Running command…");
    expect(busyLabel(tool("shell", "pending"))).toBe("Preparing command…");
    expect(busyLabel(tool("grep", "running"))).toBe("Running grep…");
    expect(busyLabel(tool("mcp_x", "pending"))).toBe("Preparing mcp_x…");
  });
});

describe("activitySummary", () => {
  it("counts finished items in order", () => {
    const items = [tool("shell"), tool("bash"), tool("edit"), thought("a"), tool("read"), tool("grep"), part("notice", {})].map((p) => item(p));
    expect(activitySummary(items)).toEqual({ label: "2 commands, 1 edit, 1 thought, 1 read, 1 tool, 1 notice", active: false });
  });
  it("falls back to the busy label of the first running item", () => {
    expect(activitySummary([item(tool("shell", "running")), item(tool("read", "pending"))])).toEqual({ label: "Running command…", active: true });
    expect(activitySummary([item(thought("x", false))])).toEqual({ label: "Thinking…", active: true });
  });
  it("treats an unfinished thought as finished once its message is closed", () => {
    expect(activitySummary([item(thought("x", false), true)]).label).toBe("1 thought");
  });
  it("summarizeActivity leaves out pinned parts awaiting permission", () => {
    const blocked = tool("shell", "awaiting_permission");
    const row = { parts: [tool("read"), blocked], pinned: [blocked] };
    expect(summarizeActivity(row, false)).toEqual({ label: "1 read", active: false });
    expect(summarizeActivity({ parts: [thought("x", false)], pinned: [] }, true)).toEqual({ label: "Thinking…", active: true });
  });

  it("Property 12: Activity label", () => {
    // Feature: timeline-opencode-layout, Property 12: Activity label
    // **Validates: Requirements 6.4, 6.5, 6.6**
    const spec = fc.oneof(
      fc.record({ k: fc.constant("tool"), name: fc.constantFrom("shell", "execute", "bash", "edit", "write", "patch", "apply_patch", "read", "grep", "glob", "list", "seek", "subagent", "mcp_x"), status: fc.constantFrom("completed", "error", "running", "pending") }),
      fc.record({ k: fc.constant("thought"), text: fc.constantFrom("", "idea"), done: fc.boolean() }),
      fc.record({ k: fc.constant("notice") }),
    );
    const bucketOf = (name: string) => (["shell", "execute", "bash"].includes(name) ? "command" : ["edit", "write", "patch", "apply_patch"].includes(name) ? "edit" : name === "read" ? "read" : "tool");
    fc.assert(
      fc.property(fc.array(spec, { maxLength: 25 }), (specs) => {
        const counts: Record<string, number> = { command: 0, edit: 0, thought: 0, read: 0, tool: 0, notice: 0 };
        const items = specs.map((s) => {
          if (s.k === "tool") {
            if (s.status !== "running" && s.status !== "pending") counts[bucketOf(s.name)]++;
            return item(tool(s.name, s.status));
          }
          if (s.k === "thought") {
            if (s.done && s.text !== "") counts.thought++;
            return item(thought(s.text, s.done));
          }
          counts.notice++;
          return item(part("notice", {}));
        });
        const expected = Object.entries(counts).filter(([, c]) => c > 0).map(([k, c]) => `${c} ${k}${c === 1 ? "" : "s"}`).join(", ");
        const r = activitySummary(items);
        if (expected !== "") expect(r.label).toBe(expected);
        else expect(r.label).toBe(items.find((i) => i.part.type !== "notice" && r.active) ? r.label : "");
      }),
      { numRuns: 200 },
    );
  });
});
