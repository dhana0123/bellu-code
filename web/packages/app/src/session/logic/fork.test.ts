import type { Message } from "@bellucode/client";
import { describe, expect, it } from "vitest";
import { forkMessageId } from "./fork";

const msg = (id: string, seq: number, role = "assistant"): Message => ({ id, role, seq, session_id: "s", time_created: 1 });

describe("forkMessageId", () => {
  const list = [msg("u1", 1, "user"), msg("a1", 2), msg("u2", 3, "user"), msg("a2", 4)];
  it("returns the next message so the fork keeps the reply itself", () => {
    expect(forkMessageId(list, list[1]!)).toBe("u2");
  });
  it("is undefined for the last message", () => {
    expect(forkMessageId(list, list[3]!)).toBeUndefined();
  });
  it("orders by seq, not by array position", () => {
    expect(forkMessageId([list[3]!, list[1]!, list[2]!, list[0]!], list[1]!)).toBe("u2");
  });
  it("is undefined for an unknown message", () => {
    expect(forkMessageId(list, msg("zz", 9))).toBeUndefined();
  });
});
