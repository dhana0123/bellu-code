import { describe, expect, it } from "vitest";
import type { Part } from "@bellucode/client";
import type { PreparingTool } from "./deltas";
import { describePart } from "../parts";
import { preparingPart, withPreparing } from "./preparing-part";

const tool = (partId: string, input = '{"path":"a'): PreparingTool => ({ partId, messageId: "m1", callId: `c-${partId}`, tool: "write", input });
const real = (id: string, status = "running"): Part => ({
  id,
  message_id: "m1",
  session_id: "s1",
  ordinal: 0,
  type: "tool",
  time_created: 1,
  time_updated: 1,
  data: { tool: "write", status, input: { path: "a.txt" } },
});

describe("preparingPart", () => {
  it("describes as a pending tool with the name and streamed input", () => {
    const view = describePart(preparingPart(tool("p1"), "s1", 3));
    expect(view).toMatchObject({ kind: "tool", id: "p1", tool: "write", status: "pending", input: '{"path":"a' });
  });
  it("carries ids and ordinal", () => {
    expect(preparingPart(tool("p1"), "s1", 3)).toMatchObject({ id: "p1", call_id: "c-p1", message_id: "m1", session_id: "s1", ordinal: 3, type: "tool" });
  });
});

describe("withPreparing", () => {
  it("appends a pending part with the id of the future real part", () => {
    const out = withPreparing([real("a")], [tool("p1")], "s1");
    expect(out.map((p) => p.id)).toEqual(["a", "p1"]);
    expect(out[1]!.ordinal).toBe(1);
  });
  it("lets the real part win when it has the same id", () => {
    const parts = [real("p1", "completed")];
    const out = withPreparing(parts, [tool("p1")], "s1");
    expect(out).toEqual(parts);
    expect(describePart(out[0]!)).toMatchObject({ status: "completed" });
  });
  it("drops the row when the preparing call ends without a part", () => {
    const parts = [real("a")];
    expect(withPreparing(parts, [tool("p1")], "s1")).toHaveLength(2);
    expect(withPreparing(parts, [], "s1").map((p) => p.id)).toEqual(["a"]);
  });
});
