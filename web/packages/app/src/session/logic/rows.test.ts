import type { Message, Part } from "@bellucode/client";
import { describe, expect, test } from "vitest";
import { toRows, turnRows, turnsOf } from "./rows";
let n = 0;
const tool = (name: string): Part => ({ id: `p${++n}`, message_id: "m", session_id: "s", ordinal: n, time_created: 0, time_updated: 0, type: "tool", data: { tool: name, status: "completed" } });
const text = (t: string): Part => ({ id: `p${++n}`, message_id: "m", session_id: "s", ordinal: n, time_created: 0, time_updated: 0, type: "text", data: { text: t } });
const reasoning = (t: string): Part => ({ ...text(t), type: "reasoning" });
const msg = (id: string, role: string, turn?: string): Message => ({ id, role, seq: ++n, session_id: "s", time_created: 0, ...(turn ? { turn_id: turn } : {}) });
const kinds = (parts: Part[]) => toRows(parts).map((r) => r.kind);
describe("toRows grouping boundaries", () => {
  test("two consecutive groupable tools form one group", () => {
    const rows = toRows([tool("read"), tool("grep")]);
    expect(rows.map((r) => r.kind)).toEqual(["tool-group"]);
    expect(rows[0]!.kind === "tool-group" && rows[0]!.parts).toHaveLength(2);
  });
  test("a single groupable tool is not grouped", () => {
    expect(kinds([tool("read")])).toEqual(["tool"]);
    expect(kinds([text("a"), tool("shell"), text("b")])).toEqual(["text", "tool", "text"]);
  });
  test("a standalone tool breaks a group", () => {
    expect(kinds([tool("read"), tool("grep"), tool("edit"), tool("glob"), tool("shell")])).toEqual(["tool-group", "tool", "tool-group"]);
    expect(kinds([tool("read"), tool("write"), tool("grep")])).toEqual(["tool", "tool", "tool"]);
  });
  test("a text or reasoning part breaks a group", () => {
    expect(kinds([tool("read"), tool("grep"), text("x"), tool("glob"), tool("list")])).toEqual(["tool-group", "text", "tool-group"]);
    expect(kinds([tool("read"), tool("grep"), reasoning("x"), tool("glob"), tool("list")])).toEqual(["tool-group", "thought", "tool-group"]);
  });
});
describe("turnRows", () => {
  test("a group spans two consecutive assistant messages of one turn", () => {
    const turns = turnsOf([msg("u", "user"), msg("a1", "assistant", "t"), msg("a2", "assistant", "t")]);
    expect(turns).toHaveLength(2);
    const turn = turns[1]!;
    if (turn.kind !== "assistant") throw new Error("expected assistant turn");
    const rows = turnRows(turn.messages, { a1: [tool("read")], a2: [tool("grep"), tool("glob")] });
    expect(rows.map((r) => r.kind)).toEqual(["tool-group"]);
    expect(rows[0]!.kind === "tool-group" && rows[0]!.parts).toHaveLength(3);
  });
  test("a text part between the messages still breaks the group", () => {
    const rows = turnRows([msg("a1", "assistant", "t"), msg("a2", "assistant", "t")], { a1: [tool("read"), tool("grep"), text("x")], a2: [tool("glob")] });
    expect(rows.map((r) => r.kind)).toEqual(["tool-group", "text", "tool"]);
  });
});
