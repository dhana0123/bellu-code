import type { Event } from "@bellucode/client";
import { describe, expect, it } from "vitest";
import { initialSessionsState, reduceSessions } from "../src/state/reducers";

describe("message.removed", () => {
  it("drops the message and its parts", () => {
    const state = {
      ...initialSessionsState(),
      messages: { s: [{ id: "a", role: "user", seq: 1, session_id: "s", time_created: 1 }, { id: "b", role: "assistant", seq: 2, session_id: "s", time_created: 2 }] },
      parts: { a: [], b: [] },
    };
    const next = reduceSessions(state, { id: 1, type: "message.removed", data: { session_id: "s", message_id: "b" } } as unknown as Event);
    expect(next.messages.s!.map((m) => m.id)).toEqual(["a"]);
    expect(Object.keys(next.parts)).toEqual(["a"]);
  });
  it("ignores an unknown session", () => {
    const state = initialSessionsState();
    expect(reduceSessions(state, { id: 1, type: "message.removed", data: { session_id: "x", message_id: "b" } } as unknown as Event)).toBe(state);
  });
});
