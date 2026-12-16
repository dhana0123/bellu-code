import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { decodeEvent } from "../src/gen/decode";
import { EVENT_TYPES } from "../src/gen/events";
import type { Event as BelluEvent } from "../src/gen/types";
import { subscribe, type EventSourceLike, type StreamDecodeError } from "../src/runtime/subscribe";
import { arbEvent } from "./arbitraries.gen";

// Feature: bellu-code-clean-rebuild, Property 9: Client skips bad stream messages
// **Validates: Requirements 11.8**

/** One SSE message as the EventSource delivers it. */
interface Msg {
  type: string;
  data: string;
  lastEventId: string;
}

type Item = { kind: "valid"; msg: Msg; expected: BelluEvent } | { kind: "bad"; msg: Msg };

const UNKNOWN_TYPES = ["bogus.event", "session.exploded", "x"] as const;

const arbValid: fc.Arbitrary<Item> = arbEvent().map((ev) => {
  // The wire form: id travels as the SSE id field, the rest as the JSON data line.
  const wire = JSON.parse(JSON.stringify(ev)) as BelluEvent;
  const msg: Msg = {
    type: wire.type,
    data: JSON.stringify(wire.data),
    lastEventId: wire.id === undefined ? "" : String(wire.id),
  };
  return { kind: "valid", msg, expected: wire };
});

// Data lines that never decode into an event of the given type.
const arbBadData: fc.Arbitrary<string> = fc.oneof(
  fc.constantFrom("", "{", "{\"a\":", "not json", "undefined", "<html>", "[1,", "{'a':1}"),
  fc.constantFrom("null", "123", "true", "\"text\"", "[]"),
);

const arbBad: fc.Arbitrary<Item> = fc.oneof(
  // Known type, payload that is not valid JSON or has the wrong shape.
  fc.record({ type: fc.constantFrom(...EVENT_TYPES), data: arbBadData }),
  // Unknown type with a payload that could be anything.
  fc.record({ type: fc.constantFrom(...UNKNOWN_TYPES), data: fc.oneof(arbBadData, fc.constant("{\"k\":1}")) }),
).map(({ type, data }) => ({ kind: "bad", msg: { type, data, lastEventId: "" } }));

const arbItems = fc.array(fc.oneof({ weight: 3, arbitrary: arbValid }, { weight: 2, arbitrary: arbBad }), {
  maxLength: 40,
});

/** A controllable EventSource: tests push messages through the registered listeners. */
class FakeSource implements EventSourceLike {
  readyState = 1;
  onopen: ((ev: Event) => unknown) | null = null;
  onerror: ((ev: Event) => unknown) | null = null;
  closed = false;
  private listeners = new Map<string, ((ev: MessageEvent) => unknown)[]>();
  addEventListener(type: string, listener: (ev: MessageEvent) => unknown): void {
    this.listeners.set(type, [...(this.listeners.get(type) ?? []), listener]);
  }
  close(): void {
    this.closed = true;
  }
  emit(m: Msg): void {
    for (const l of this.listeners.get(m.type) ?? []) {
      l({ type: m.type, data: m.data, lastEventId: m.lastEventId } as unknown as MessageEvent);
    }
  }
}

function run(items: Item[]) {
  const source = new FakeSource();
  const events: BelluEvent[] = [];
  const errors: StreamDecodeError[] = [];
  const close = subscribe<BelluEvent>({
    baseUrl: "http://127.0.0.1:1",
    spec: {
      operation: "event.subscribe",
      method: "GET",
      path: "/api/event",
      decode: decodeEvent,
    } as never,
    onEvent: (e) => events.push(e),
    onDecodeError: (e) => errors.push(e),
    // Listen for the unknown names too, so those messages reach the decoder.
    eventTypes: [...EVENT_TYPES, ...UNKNOWN_TYPES],
    eventSource: () => source,
  });
  for (const it of items) source.emit(it.msg);
  return { source, events, errors, close };
}

describe("Property 9: Client skips bad stream messages", () => {
  it("delivers exactly the valid events in order and reports one decode error per bad message", () => {
    fc.assert(
      fc.property(arbItems, (items) => {
        const { events, errors, source, close } = run(items);
        const expected = items.flatMap((i) => (i.kind === "valid" ? [i.expected] : []));
        const bad = items.flatMap((i) => (i.kind === "bad" ? [i.msg] : []));
        expect(events).toEqual(expected);
        expect(errors.map((e) => [e.eventType, e.raw])).toEqual(bad.map((m) => [m.type, m.data]));
        // The stream was not closed by a bad message.
        expect(source.closed).toBe(false);
        close();
        expect(source.closed).toBe(true);
      }),
      { numRuns: 100 },
    );
  });

  it("keeps reading after a bad message", () => {
    fc.assert(
      fc.property(arbBad, arbValid, (bad, good) => {
        if (good.kind !== "valid" || bad.kind !== "bad") return;
        const { events, errors } = run([bad, good]);
        expect(errors).toHaveLength(1);
        expect(events).toEqual([good.expected]);
      }),
      { numRuns: 50 },
    );
  });
});
