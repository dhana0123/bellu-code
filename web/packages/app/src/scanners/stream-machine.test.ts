import fc from "fast-check";
import { describe, expect, it } from "vitest";
import {
  MAX_FAILURES,
  POLL_MS,
  backoffMs,
  initialStreamState,
  selectLastEventId,
  selectPolling,
  selectShouldStream,
  transition,
  type StreamEvent,
  type StreamState,
} from "./stream-machine";

const run = (events: readonly StreamEvent[], from: StreamState = initialStreamState) => events.reduce(transition, from);
const RUNS = { numRuns: 200 };

const eventArb: fc.Arbitrary<StreamEvent> = fc.oneof(
  fc.constant<StreamEvent>({ type: "start" }),
  fc.constant<StreamEvent>({ type: "open" }),
  fc.constant<StreamEvent>({ type: "error" }),
  fc.constant<StreamEvent>({ type: "retryDue" }),
  fc.record({ type: fc.constant("message" as const), id: fc.option(fc.nat(), { nil: undefined }) }),
);

describe("stream machine", () => {
  it("walks the happy path and reconnects with the kept id", () => {
    let s = run([{ type: "start" }, { type: "message", id: 7 }]);
    expect(s.phase).toBe("open");
    expect(selectShouldStream(s)).toBe(true);
    s = run([{ type: "error" }], s);
    expect(s).toMatchObject({ phase: "backoff", attempt: 1 });
    s = run([{ type: "retryDue" }], s);
    expect(s.phase).toBe("connecting");
    expect(selectLastEventId(s)).toBe(7);
    expect(run([{ type: "done" }], s).phase).toBe("closed");
  });

  it("resets the failure count on a message and polls after five failures", () => {
    let s = run([{ type: "start" }, { type: "error" }, { type: "retryDue" }, { type: "message" }]);
    expect(s.attempt).toBe(0);
    for (let i = 0; i < MAX_FAILURES; i++) s = run([{ type: "error" }, { type: "retryDue" }], s);
    expect(selectPolling(s)).toBe(true);
    expect(selectShouldStream(s)).toBe(false);
    expect(run([{ type: "idle" }], s).phase).toBe("closed");
    expect(run([{ type: "dispose" }], s).phase).toBe("closed");
    expect(POLL_MS).toBe(5000);
  });

  // Feature: scan-findings-parity, Property 10: Backoff delay follows the capped exponential formula
  it("Property 10: backoffMs is min(30000, 1000*2^(n-1)) and non-decreasing", () => {
    // **Validates: Requirements 5.4**
    fc.assert(
      fc.property(fc.integer({ min: 1, max: 2000 }), (n) => {
        expect(backoffMs(n)).toBe(Math.min(30000, 1000 * 2 ** (n - 1)));
        expect(backoffMs(n + 1)).toBeGreaterThanOrEqual(backoffMs(n));
      }),
      RUNS,
    );
  });

  // Feature: scan-findings-parity, Property 11: resumes with last applied id and gives up after five failures
  it("Property 11: last event id tracks the latest message id", () => {
    // **Validates: Requirements 5.5**
    fc.assert(
      fc.property(fc.array(eventArb, { maxLength: 60 }), (events) => {
        const s = run(events);
        const ids = events.flatMap((e) => (e.type === "message" && e.id !== undefined ? [e.id] : []));
        expect(selectLastEventId(s)).toBe(ids.at(-1));
      }),
      RUNS,
    );
  });

  it("Property 11: five consecutive errors without a message end in polling and stay there", () => {
    // **Validates: Requirements 5.6, 5.7**
    fc.assert(
      fc.property(
        fc.array(fc.nat(), { maxLength: 4 }),
        fc.array(eventArb, { maxLength: 30 }),
        (ids, after) => {
          // Interleaved messages, each followed by a failure run that never reaches five.
          let s = run([{ type: "start" }]);
          for (const id of ids) s = run([{ type: "message", id }, { type: "error" }, { type: "retryDue" }], s);
          s = run([{ type: "message" }], s);
          for (let i = 0; i < MAX_FAILURES; i++) {
            expect(selectPolling(s)).toBe(false);
            s = run([{ type: "error" }, { type: "retryDue" }], s);
          }
          expect(selectPolling(s)).toBe(true);
          const end = run(after, s);
          expect(end.phase).toBe("polling");
          expect(selectShouldStream(end)).toBe(false);
        },
      ),
      RUNS,
    );
  });
});
