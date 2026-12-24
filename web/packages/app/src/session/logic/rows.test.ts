import type { Message, Part } from "@bellucode/client";
import { describe, expect, test } from "vitest";
import { forcedVisible, rowKey, rowParts, toRows, turnRows, turnsOf, type Row, type RowOptions } from "./rows";

let n = 0;
const base = (type: string, data: unknown, message = "m"): Part => ({ id: `p${++n}`, message_id: message, session_id: "s", ordinal: n, time_created: 0, time_updated: 0, type, data });
const tool = (name: string, status = "completed", message = "m"): Part => base("tool", { tool: name, status }, message);
const text = (t: string, message = "m"): Part => base("text", { text: t }, message);
const reasoning = (t: string): Part => base("reasoning", { text: t });
const msg = (id: string, role: string, turn?: string): Message => ({ id, role, seq: ++n, session_id: "s", time_created: 0, ...(turn ? { turn_id: turn } : {}) });
const opts = (grouping: RowOptions["grouping"], verbosity: RowOptions["verbosity"]): RowOptions => ({ grouping, verbosity });
const kinds = (rows: Row[]) => rows.map((r) => r.kind);
const ctx = { openCallIds: new Set<string>() };

describe("forcedVisible", () => {
  test("errors, pending permissions and open call ids force tools visible", () => {
    expect(forcedVisible(tool("read", "error"), ctx)).toBe(true);
    expect(forcedVisible(tool("read", "awaiting_permission"), ctx)).toBe(true);
    expect(forcedVisible(tool("read"), ctx)).toBe(false);
    const open = { ...tool("question", "running"), call_id: "c1" };
    expect(forcedVisible(open, { openCallIds: new Set(["c1"]) })).toBe(true);
    expect(forcedVisible(open, ctx)).toBe(false);
  });
  test("error notices and unfinished compactions are forced", () => {
    expect(forcedVisible(base("notice", { level: "error" }), ctx)).toBe(true);
    expect(forcedVisible(base("notice", { level: "info" }), ctx)).toBe(false);
    expect(forcedVisible(base("compaction", { status: "failed" }), ctx)).toBe(true);
    expect(forcedVisible(base("compaction", { status: "completed" }), ctx)).toBe(false);
  });
});

describe("toRows", () => {
  test("auto groups adjacent exploration tools, a single one too (Req 5.1, 5.2)", () => {
    expect(kinds(toRows([tool("read"), tool("grep"), tool("glob")], opts("auto", "medium")))).toEqual(["exploration"]);
    expect(kinds(toRows([tool("read")], opts("auto", "high")))).toEqual(["exploration"]);
  });
  test("none emits each exploration tool as a tool row (Req 5.3)", () => {
    expect(kinds(toRows([tool("read"), tool("grep")], opts("none", "medium")))).toEqual(["tool", "tool"]);
  });
  test("a non-exploration part ends an exploration group (Req 5.4)", () => {
    expect(kinds(toRows([tool("read"), tool("shell"), tool("grep")], opts("auto", "medium")))).toEqual(["exploration", "tool", "exploration"]);
  });
  test("medium keeps thoughts, other tools and notices as own rows (Req 7)", () => {
    const parts = [reasoning("a"), tool("shell"), tool("edit"), base("notice", { level: "info" })];
    expect(kinds(toRows(parts, opts("auto", "medium")))).toEqual(["thought", "tool", "tool", "notice"]);
  });
  test("low wraps a run in one activity row with nested exploration (Req 6)", () => {
    const rows = toRows([reasoning("a"), tool("read"), tool("grep"), tool("shell"), text("done"), tool("edit")], opts("auto", "low"));
    expect(kinds(rows)).toEqual(["activity", "text", "activity"]);
    const first = rows[0]!;
    expect(first.kind === "activity" && kinds(first.children)).toEqual(["thought", "exploration", "tool"]);
  });
  test("low with grouping none nests plain tool rows (Req 6.3)", () => {
    const rows = toRows([tool("read"), tool("grep")], opts("none", "low"));
    expect(rows[0]!.kind === "activity" && kinds(rows[0]!.children)).toEqual(["tool", "tool"]);
  });
  test("standalone parts and question tools are their own rows and close groups (Req 4.1, 4.2, 9.4)", () => {
    const rows = toRows([tool("read"), text("x"), tool("grep"), tool("question", "running"), base("attachment", {}), base("compaction", { status: "completed" })], opts("auto", "medium"));
    expect(kinds(rows)).toEqual(["exploration", "text", "exploration", "tool", "attachment", "compaction"]);
  });
  test("forced parts stay in the group and are pinned (Req 9.1)", () => {
    const failed = tool("grep", "error");
    const rows = toRows([tool("read"), failed, tool("glob")], opts("auto", "medium"));
    expect(kinds(rows)).toEqual(["exploration"]);
    const row = rows[0]!;
    expect(row.kind === "exploration" && row.pinned).toEqual([failed]);
    const open = { ...tool("question", "running"), call_id: "c1" };
    const lowRows = toRows([tool("shell"), open], opts("auto", "low"));
    expect(lowRows.map(kindsOf)).toEqual(["activity", "tool"]);
  });
  test("unknown part types are dropped; row key is the first part id (Req 4.6)", () => {
    const a = tool("read");
    const rows = toRows([base("mystery", {}), a, tool("grep")], opts("auto", "medium"));
    expect(rows).toHaveLength(1);
    expect(rowKey(rows[0]!)).toBe(a.id);
    expect(rowParts(rows[0]!)).toHaveLength(2);
  });
});
const kindsOf = (r: Row) => r.kind;

describe("turnRows", () => {
  test("a group spans two consecutive assistant messages of one turn (Req 4.5)", () => {
    const turns = turnsOf([msg("u", "user"), msg("a1", "assistant", "t"), msg("a2", "assistant", "t")]);
    expect(turns).toHaveLength(2);
    const turn = turns[1]!;
    if (turn.kind !== "assistant") throw new Error("expected assistant turn");
    const rows = turnRows(turn.messages, { a1: [tool("read", "completed", "a1")], a2: [tool("grep", "completed", "a2"), tool("glob", "completed", "a2")] }, opts("auto", "medium"));
    expect(kinds(rows)).toEqual(["exploration"]);
    expect(rowParts(rows[0]!)).toHaveLength(3);
  });
  test("a text part between messages breaks the group", () => {
    const rows = turnRows(
      [msg("a1", "assistant", "t"), msg("a2", "assistant", "t")],
      { a1: [tool("read", "completed", "a1"), tool("grep", "completed", "a1"), text("x", "a1")], a2: [tool("glob", "completed", "a2")] },
      opts("auto", "medium"),
    );
    expect(kinds(rows)).toEqual(["exploration", "text", "exploration"]);
  });
});
