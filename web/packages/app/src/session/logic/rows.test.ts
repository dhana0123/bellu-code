import type { Message, Part } from "@bellucode/client";
import { describe, expect, test } from "vitest";
import { categoryOf, forcedVisible, noticePlacement, toRows, turnRows, turnsOf, type Row } from "./rows";
import { PRESETS, type PresetId, type TimelineDetail } from "./timeline-settings";
let n = 0;
const base = (type: string, data: unknown, message = "m"): Part => ({ id: `p${++n}`, message_id: message, session_id: "s", ordinal: n, time_created: 0, time_updated: 0, type, data });
const tool = (name: string, status = "completed", message = "m"): Part => base("tool", { tool: name, status }, message);
const text = (t: string, message = "m"): Part => base("text", { text: t }, message);
const reasoning = (t: string): Part => base("reasoning", { text: t });
const msg = (id: string, role: string, turn?: string): Message => ({ id, role, seq: ++n, session_id: "s", time_created: 0, ...(turn ? { turn_id: turn } : {}) });
const preset = (id: PresetId): TimelineDetail => PRESETS.find((p) => p.id === id)!.value;
const kinds = (rows: Row[]) => rows.map((r) => r.kind);
const ids = (rows: Row[]) => rows.flatMap((r) => (r.kind === "group" ? r.parts.map((p) => p.id) : [r.part.id]));
const ctx = { openCallIds: new Set<string>() };

describe("categoryOf", () => {
  test("classifies parts per Req 10.5", () => {
    expect(categoryOf(reasoning("x"), [])).toBe("thinking");
    for (const t of ["shell", "execute", "bash"]) expect(categoryOf(tool(t), [])).toBe("shell");
    for (const t of ["edit", "write", "patch", "apply_patch"]) expect(categoryOf(tool(t), [])).toBe("edit");
    for (const t of ["subagent", "task"]) expect(categoryOf(tool(t), [])).toBe("subagents");
    expect(categoryOf(base("compaction", {}), [])).toBe("notices");
    expect(categoryOf(base("notice", {}), [])).toBe("notices");
    for (const t of ["read", "github_search", "Shell", "whatever"]) expect(categoryOf(tool(t), [])).toBe("tools");
  });
  test("text followed by a tool of the same message is commentary; other text has no category (Req 10.6)", () => {
    expect(categoryOf(text("x"), [tool("read")])).toBe("commentary");
    expect(categoryOf(text("x"), [tool("read", "completed", "other")])).toBeUndefined();
    expect(categoryOf(text("x"), [text("y")])).toBeUndefined();
    expect(categoryOf(base("attachment", {}), [])).toBeUndefined();
    expect(categoryOf(base("finish", {}), [])).toBeUndefined();
  });
});

describe("forcedVisible", () => {
  test("errors, pending permissions and open call ids force tools visible (Req 10.11)", () => {
    expect(forcedVisible(tool("read", "error"), ctx)).toBe(true);
    expect(forcedVisible(tool("read", "awaiting_permission"), ctx)).toBe(true);
    expect(forcedVisible(tool("read"), ctx)).toBe(false);
    const open = { ...tool("question", "running"), call_id: "c1" };
    expect(forcedVisible(open, { openCallIds: new Set(["c1"]) })).toBe(true);
    expect(forcedVisible(open, ctx)).toBe(false);
  });
  test("error notices and unfinished compactions are forced (Req 10.13)", () => {
    expect(forcedVisible(base("notice", { level: "error" }), ctx)).toBe(true);
    expect(forcedVisible(base("notice", { level: "info" }), ctx)).toBe(false);
    expect(forcedVisible(base("compaction", { status: "failed" }), ctx)).toBe(true);
    expect(forcedVisible(base("compaction", { status: "completed" }), ctx)).toBe(false);
  });
});

describe("toRows", () => {
  test("grouped parts of mixed categories fold into one group; a run of one is its own row (Req 10.9)", () => {
    const rows = toRows([reasoning("a"), tool("read"), tool("shell"), tool("edit")], preset("compact"));
    expect(kinds(rows)).toEqual(["group"]);
    expect(rows[0]!.kind === "group" && rows[0]!.parts).toHaveLength(4);
    expect(kinds(toRows([tool("read")], preset("compact")))).toEqual(["tool"]);
  });
  test("a separate part ends a run; hidden parts do not (Req 10.8, 10.9)", () => {
    const d = preset("compact");
    expect(kinds(toRows([tool("read"), tool("grep"), tool("subagent"), tool("glob"), tool("list")], d))).toEqual(["group", "tool", "group"]);
    const hidden: TimelineDetail = { ...d, shell: { placement: "hidden", details: "collapsed" } };
    expect(kinds(toRows([tool("read"), tool("shell"), tool("grep")], hidden))).toEqual(["group"]);
  });
  test("everything preset gives each part its own row", () => {
    expect(kinds(toRows([reasoning("a"), tool("read"), tool("grep"), text("done")], preset("everything")))).toEqual(["thought", "tool", "tool", "text"]);
  });
  test("messages preset hides all but text, attachments, finish and forced parts (Req 10.6, 10.7, 10.10, 10.11)", () => {
    const parts = [reasoning("a"), text("looking"), tool("read"), tool("shell", "error"), base("attachment", {}), text("done"), base("finish", { reason: "stop" })];
    const rows = toRows(parts, preset("messages"));
    // Commentary ("looking") stays: the messages preset keeps commentary separate.
    expect(kinds(rows)).toEqual(["text", "tool", "attachment", "text", "finish"]);
    expect(ids(rows)).toEqual([parts[1]!.id, parts[3]!.id, parts[4]!.id, parts[5]!.id, parts[6]!.id]);
  });
  test("a forced part in a grouped category shows as its own row", () => {
    expect(kinds(toRows([tool("read"), tool("grep", "error"), tool("glob")], preset("compact")))).toEqual(["tool", "tool", "tool"]);
  });
  test("notice parts get a notice row", () => {
    expect(kinds(toRows([base("notice", { level: "info" })], preset("everything")))).toEqual(["notice"]);
  });
});

describe("turnRows", () => {
  test("a group spans two consecutive assistant messages of one turn", () => {
    const turns = turnsOf([msg("u", "user"), msg("a1", "assistant", "t"), msg("a2", "assistant", "t")]);
    expect(turns).toHaveLength(2);
    const turn = turns[1]!;
    if (turn.kind !== "assistant") throw new Error("expected assistant turn");
    const rows = turnRows(turn.messages, { a1: [tool("read", "completed", "a1")], a2: [tool("grep", "completed", "a2"), tool("glob", "completed", "a2")] }, preset("compact"));
    expect(kinds(rows)).toEqual(["group"]);
    expect(rows[0]!.kind === "group" && rows[0]!.parts).toHaveLength(3);
  });
  test("a final text part between the messages still breaks the group", () => {
    const rows = turnRows(
      [msg("a1", "assistant", "t"), msg("a2", "assistant", "t")],
      { a1: [tool("read", "completed", "a1"), tool("grep", "completed", "a1"), text("x", "a1")], a2: [tool("glob", "completed", "a2")] },
      preset("compact"),
    );
    expect(kinds(rows)).toEqual(["group", "text", "tool"]);
  });
});

describe("noticePlacement", () => {
  const synthetic = (notice?: { source?: string; state?: string }): Message => ({ ...msg("n", "user"), synthetic: true, ...(notice ? { notice } : {}) }) as Message;
  test("subagent notices follow subagents, others follow notices (Req 10.12)", () => {
    const d: TimelineDetail = { ...preset("compact"), subagents: { placement: "hidden" }, notices: { placement: "grouped" } };
    expect(noticePlacement(synthetic({ source: "subagent", state: "completed" }), d)).toBe("hidden");
    expect(noticePlacement(synthetic({ source: "shell", state: "completed" }), d)).toBe("separate");
    expect(noticePlacement(synthetic(), d)).toBe("separate");
    expect(noticePlacement(synthetic({ source: "shell", state: "completed" }), preset("messages"))).toBe("hidden");
  });
  test("failed notices are always separate (Req 10.13)", () => {
    expect(noticePlacement(synthetic({ source: "subagent", state: "failed" }), preset("messages"))).toBe("separate");
    expect(noticePlacement(synthetic({ source: "shell", state: "error" }), preset("messages"))).toBe("separate");
  });
});
