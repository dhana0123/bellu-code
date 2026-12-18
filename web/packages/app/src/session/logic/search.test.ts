import type { Message, Part } from "@bellucode/client";
import { describe, expect, it } from "vitest";
import { findMatches } from "./search";

const msg = (id: string) => ({ id }) as unknown as Message;
const part = (id: string, messageId: string, type: string, text: string): Part =>
  ({ id, message_id: messageId, type, data: { text }, ordinal: 0, session_id: "s", time_created: 0, time_updated: 0 }) as Part;

describe("findMatches", () => {
  const messages = [msg("m1"), msg("m2")];
  const parts = {
    m1: [part("p1", "m1", "text", "Hello hello"), part("p2", "m1", "reasoning", "hello")],
    m2: [part("p3", "m2", "text", "say HELLO")],
  };

  it("returns nothing for an empty query", () => {
    expect(findMatches(messages, parts, "")).toEqual([]);
  });

  it("matches case-insensitively over text parts only, in message order", () => {
    expect(findMatches(messages, parts, "hello")).toEqual([
      { messageId: "m1", partId: "p1", start: 0, end: 5 },
      { messageId: "m1", partId: "p1", start: 6, end: 11 },
      { messageId: "m2", partId: "p3", start: 4, end: 9 },
    ]);
  });

  it("returns nothing when the query is longer than any text", () => {
    expect(findMatches(messages, parts, "x".repeat(100))).toEqual([]);
  });

  it("does not report overlapping matches", () => {
    const r = findMatches([msg("m")], { m: [part("p", "m", "text", "aaaa")] }, "aaa");
    expect(r).toEqual([{ messageId: "m", partId: "p", start: 0, end: 3 }]);
  });
});
