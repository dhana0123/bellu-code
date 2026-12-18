import type { Event, InboxItem } from "@bellucode/client";
import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { applyInboxEvent, deliveryFor, otherDelivery, pendingFor, previewText, queueParked } from "./inbox";

const item = (id: string, seq: number, over: Partial<InboxItem> = {}): InboxItem => ({
  id, seq, session_id: "s", kind: "prompt", delivery: "steer", status: "pending", text: id, time_created: 1, time_updated: 1, ...over,
});
const ev = (type: "inbox.added" | "inbox.changed" | "inbox.delivered" | "inbox.removed", it: InboxItem) => ({ type, data: { item: it } }) as Event;

describe("inbox helpers", () => {
  it("adds in seq order, replaces on change and drops delivered or removed items", () => {
    let list = applyInboxEvent([], "s", ev("inbox.added", item("b", 2)));
    list = applyInboxEvent(list, "s", ev("inbox.added", item("a", 1)));
    expect(list.map((i) => i.id)).toEqual(["a", "b"]);
    list = applyInboxEvent(list, "s", ev("inbox.changed", item("a", 1, { delivery: "queue" })));
    expect(list[0]!.delivery).toBe("queue");
    list = applyInboxEvent(list, "s", ev("inbox.delivered", item("a", 1, { status: "delivered" })));
    list = applyInboxEvent(list, "s", ev("inbox.removed", item("b", 2, { status: "cancelled" })));
    expect(list).toEqual([]);
  });
  it("ignores other sessions and other event types", () => {
    const list = [item("a", 1)];
    expect(applyInboxEvent(list, "s", ev("inbox.added", item("x", 2, { session_id: "other" })))).toBe(list);
    expect(applyInboxEvent(list, "s", { type: "server.heartbeat", data: {} } as Event)).toBe(list);
  });
  it("previews the first non-empty line, cut with an ellipsis", () => {
    expect(previewText({ kind: "prompt", text: "\n  first line \nsecond" })).toBe("first line");
    expect(previewText({ kind: "prompt", text: "x".repeat(100) }, 10)).toBe(`${"x".repeat(9)}…`);
    expect(previewText({ kind: "compact" })).toBe("Compact the conversation");
  });
  it("chooses the delivery and the parked state", () => {
    expect(deliveryFor(false, true)).toBeUndefined();
    expect(deliveryFor(true, false)).toBeUndefined();
    expect(deliveryFor(true, true)).toBe("queue");
    expect(otherDelivery("steer")).toBe("queue");
    expect(otherDelivery("queue")).toBe("steer");
    expect(queueParked([item("a", 1)], false)).toBe(true);
    expect(queueParked([item("a", 1)], true)).toBe(false);
    expect(queueParked([], false)).toBe(false);
  });

  it("any event sequence leaves only pending items of the session, unique and in seq order", () => {
    const types = ["inbox.added", "inbox.changed", "inbox.delivered", "inbox.removed"] as const;
    const step = fc.record({
      type: fc.constantFrom(...types),
      id: fc.constantFrom("a", "b", "c", "d"),
      session: fc.constantFrom("s", "other"),
      delivery: fc.constantFrom("steer", "queue"),
      pending: fc.boolean(),
    });
    fc.assert(
      fc.property(fc.array(step, { maxLength: 30 }), (steps) => {
        let list: readonly InboxItem[] = [];
        for (const st of steps) {
          const seq = st.id.charCodeAt(0);
          const status = st.type === "inbox.added" || (st.type === "inbox.changed" && st.pending) ? "pending" : "delivered";
          list = applyInboxEvent(list, "s", ev(st.type, item(st.id, seq, { session_id: st.session, delivery: st.delivery, status })));
        }
        expect(list.every((i) => i.session_id === "s" && i.status === "pending")).toBe(true);
        expect(new Set(list.map((i) => i.id)).size).toBe(list.length);
        expect(list).toEqual(pendingFor(list, "s"));
      }),
      { numRuns: 100 },
    );
  });
});
