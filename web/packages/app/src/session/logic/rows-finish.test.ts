import type { Message, Part } from "@bellucode/client";
import { describe, expect, test } from "vitest";
import { categoryOf, forcedVisible, toRows, turnRows, type Row } from "./rows";
import { PRESETS, type PresetId, type TimelineDetail } from "./timeline-settings";

let n = 0;
const base = (type: string, data: unknown, message = "m"): Part => ({ id: `p${++n}`, message_id: message, session_id: "s", ordinal: n, time_created: 0, time_updated: 0, type, data });
const tool = (name: string, message = "m"): Part => base("tool", { tool: name, status: "completed" }, message);
const finish = (reason: string, message = "m"): Part => base("finish", { reason }, message);
const msg = (id: string, turn: string): Message => ({ id, role: "assistant", seq: ++n, session_id: "s", time_created: 0, turn_id: turn });
const preset = (id: PresetId): TimelineDetail => PRESETS.find((p) => p.id === id)!.value;
const kinds = (rows: Row[]) => rows.map((r) => r.kind);
const ctx = { openCallIds: new Set<string>() };

describe("tool_calls finish hiding (Req 10)", () => {
  test("a tool_calls finish part is hidden and never forced visible (Req 10.1)", () => {
    const f = finish("tool_calls");
    expect(categoryOf(f, [])).toBe("hidden-finish");
    expect(forcedVisible(f, ctx)).toBe(false);
    for (const id of ["compact", "everything", "messages"] as const) expect(toRows([f], preset(id))).toEqual([]);
  });

  test("two tool rows around a tool_calls finish share one group (Req 10.2)", () => {
    const rows = toRows([tool("read"), finish("tool_calls"), tool("grep")], preset("compact"));
    expect(kinds(rows)).toEqual(["group"]);
    expect(rows[0]!.kind === "group" && rows[0]!.parts).toHaveLength(2);
  });

  test("stop and length finish rows still render (Req 10.3)", () => {
    for (const reason of ["stop", "length"]) {
      const f = finish(reason);
      expect(categoryOf(f, [])).toBeUndefined();
      expect(kinds(toRows([f], preset("compact")))).toEqual(["finish"]);
    }
    expect(kinds(toRows([tool("read"), tool("grep"), finish("stop")], preset("compact")))).toEqual(["group", "finish"]);
  });

  test("a finish between tool parts of two assistant messages of one turn does not split the group (Req 12.6)", () => {
    const rows = turnRows(
      [msg("a1", "t"), msg("a2", "t")],
      { a1: [tool("read", "a1"), finish("tool_calls", "a1")], a2: [tool("grep", "a2"), tool("glob", "a2"), finish("stop", "a2")] },
      preset("compact"),
    );
    expect(kinds(rows)).toEqual(["group", "finish"]);
    expect(rows[0]!.kind === "group" && rows[0]!.parts).toHaveLength(3);
  });
});
