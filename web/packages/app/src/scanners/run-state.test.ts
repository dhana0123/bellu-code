import type { ScanRoot, ScanStreamEvent, ScanStreamMessage } from "@bellucode/client";
import fc from "fast-check";
import { describe, expect, test } from "vitest";
import { applyRunMessage, MAX_EVENTS, needsListPoll, type RunState } from "./run-state";

const NUM_RUNS = 100;
const ENGINES = ["secrets", "iac", "vuln", "code"];
const ev = (seq: number, kind: string, engine?: string, status?: string): ScanStreamMessage => ({
  kind: "event",
  id: String(seq),
  event: { seq, ts: "t", kind, engine, status },
});
const fold = (messages: readonly ScanStreamMessage[]): RunState =>
  messages.reduce<RunState | undefined>((run, m) => applyRunMessage(run, m), undefined) ??
  applyRunMessage(undefined, { kind: "done", status: "x" });

const root = (status: string, scanId?: string): ScanRoot => ({ path: "/p", status, engines: [], scanId });

describe("applyRunMessage", () => {
  test("applies progress, start and end", () => {
    let run = applyRunMessage(undefined, { kind: "progress", percent: 40 });
    run = applyRunMessage(run, ev(1, "engine_start", "secrets"));
    run = applyRunMessage(run, ev(2, "engine_end", "secrets", "ran"));
    expect(run.percent).toBe(40);
    expect(run.started).toEqual(["secrets"]);
    expect(run.ended).toEqual({ secrets: "ran" });
    expect(run.events).toHaveLength(2);
  });

  test("a lower percent keeps the higher one; done and unknown statuses leave engines alone", () => {
    let run = applyRunMessage(undefined, { kind: "progress", percent: 60 });
    run = applyRunMessage(run, { kind: "progress", percent: 20 });
    run = applyRunMessage(run, { kind: "done", status: "succeeded" });
    run = applyRunMessage(run, ev(1, "engine_end", "iac", "weird"));
    expect(run.percent).toBe(60);
    expect(run.ended).toEqual({});
  });

  test("a later engine_end replaces the earlier status", () => {
    const run = fold([ev(1, "engine_end", "iac", "failed"), ev(2, "engine_end", "iac", "ran")]);
    expect(run.ended.iac).toBe("ran");
  });

  test("Property 9: run percent never decreases", () => {
    // **Validates: Requirements 5.2**
    fc.assert(
      fc.property(fc.array(fc.integer({ min: 0, max: 100 })), (percents) => {
        let run: RunState | undefined;
        let prev = 0;
        for (const percent of percents) {
          run = applyRunMessage(run, { kind: "progress", percent });
          expect(run.percent).toBeGreaterThanOrEqual(prev);
          prev = run.percent ?? 0;
        }
      }),
      { numRuns: NUM_RUNS },
    );
  });

  test("Property 13: engine status reflects the latest event", () => {
    // **Validates: Requirements 6.1, 6.3, 6.4**
    const arb = fc.array(
      fc.record({
        engine: fc.constantFrom(...ENGINES),
        end: fc.boolean(),
        status: fc.constantFrom("ran", "skipped", "failed"),
      }),
    );
    fc.assert(
      fc.property(arb, (items) => {
        const run = fold(items.map((x, i) => (x.end ? ev(i, "engine_end", x.engine, x.status) : ev(i, "engine_start", x.engine))));
        const lastEnd = new Map<string, string>();
        for (const x of items) if (x.end) lastEnd.set(x.engine, x.status);
        for (const [engine, status] of lastEnd) expect(run.ended[engine]).toBe(status);
        expect(Object.keys(run.ended).sort()).toEqual([...lastEnd.keys()].sort());
        for (const x of items) expect(run.started).toContain(x.engine);
      }),
      { numRuns: NUM_RUNS },
    );
  });

  test("Property 14: event log keeps the newest 500, in order", () => {
    // **Validates: Requirements 6.5**
    fc.assert(
      fc.property(fc.integer({ min: 0, max: 1200 }), (count) => {
        const messages = Array.from({ length: count }, (_, i) => ev(i, "file"));
        const run = fold(messages);
        const seqs = run.events.map((e: ScanStreamEvent) => e.seq);
        const expected = Array.from({ length: count }, (_, i) => i).slice(-MAX_EVENTS);
        expect(seqs).toEqual(expected);
        expect(run.events.length).toBe(Math.min(count, 500));
      }),
      { numRuns: NUM_RUNS },
    );
  });
});

describe("needsListPoll", () => {
  test("examples", () => {
    expect(needsListPoll([])).toBe(false);
    expect(needsListPoll([root("running")])).toBe(true);
    expect(needsListPoll([root("running", "s1")])).toBe(false);
  });

  test("Property 12: polls exactly for busy roots without a scan id", () => {
    // **Validates: Requirements 5.9**
    const arb = fc.array(
      fc.record({
        status: fc.constantFrom("never", "queued", "running", "succeeded", "failed"),
        scanId: fc.option(fc.constantFrom("a", "b"), { nil: undefined }),
      }),
    );
    fc.assert(
      fc.property(arb, (items) => {
        const expected = items.some((i) => (i.status === "queued" || i.status === "running") && i.scanId === undefined);
        expect(needsListPoll(items.map((i) => root(i.status, i.scanId)))).toBe(expected);
      }),
      { numRuns: NUM_RUNS },
    );
  });
});
