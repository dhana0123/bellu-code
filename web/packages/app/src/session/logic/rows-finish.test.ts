import type { Message, Part } from "@bellucode/client";
import { describe, expect, test } from "vitest";
import { forcedVisible, rowParts, toRows, turnRows, type Row, type RowOptions } from "./rows";

let n = 0;
const base = (type: string, data: unknown, message = "m"): Part => ({ id: `p${++n}`, message_id: message, session_id: "s", ordinal: n, time_created: 0, time_updated: 0, type, data });
const tool = (name: string, message = "m"): Part => base("tool", { tool: name, status: "completed" }, message);
const finish = (reason: string, message = "m"): Part => base("finish", { reason }, message);
const msg = (id: string, turn: string): Message => ({ id, role: "assistant", seq: ++n, session_id: "s", time_created: 0, turn_id: turn });
const kinds = (rows: Row[]) => rows.map((r) => r.kind);
const ctx = { openCallIds: new Set<string>() };
const auto: RowOptions = { grouping: "auto", verbosity: "medium" };
const low: RowOptions = { grouping: "auto", verbosity: "low" };

describe("tool_calls finish hiding (Req 4.3, 9.6)", () => {
  test("a tool_calls finish part yields no row and is never forced visible", () => {
    const f = finish("tool_calls");
    expect(forcedVisible(f, ctx)).toBe(false);
    for (const opts of [auto, low, { grouping: "none", verbosity: "high" } as RowOptions]) expect(toRows([f], opts)).toEqual([]);
  });
  test("two exploration tools around a tool_calls finish share one group", () => {
    const rows = toRows([tool("read"), finish("tool_calls"), tool("grep")], auto);
    expect(kinds(rows)).toEqual(["exploration"]);
    expect(rowParts(rows[0]!)).toHaveLength(2);
  });
  test("a stop finish renders its own row and closes the group", () => {
    const f = finish("stop");
    expect(kinds(toRows([f], auto))).toEqual(["finish"]);
    expect(kinds(toRows([tool("read"), tool("grep"), f], auto))).toEqual(["exploration", "finish"]);
    expect(kinds(toRows([tool("shell"), f], low))).toEqual(["activity", "finish"]);
  });
  test("a tool_calls finish between two messages of one turn does not split the group", () => {
    const rows = turnRows(
      [msg("a1", "t"), msg("a2", "t")],
      { a1: [tool("read", "a1"), finish("tool_calls", "a1")], a2: [tool("grep", "a2"), tool("glob", "a2"), finish("stop", "a2")] },
      auto,
    );
    expect(kinds(rows)).toEqual(["exploration", "finish"]);
    expect(rowParts(rows[0]!)).toHaveLength(3);
  });
});
