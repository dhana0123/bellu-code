import type { ScanStreamMessage } from "@bellucode/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { startProgressStream } from "./stream";

type Open = (scanId: string, opts: { lastEventId?: string; signal: AbortSignal }) => AsyncIterable<ScanStreamMessage>;

const flush = async () => {
  for (let i = 0; i < 20; i++) await Promise.resolve();
};

/** A stream the test feeds by hand and that throws when its signal aborts. */
function controlled() {
  const queue: ScanStreamMessage[] = [];
  let wake: (() => void) | undefined;
  let fail: ((e: unknown) => void) | undefined;
  const signals: AbortSignal[] = [];
  const open: Open = (_id, opts) => {
    signals.push(opts.signal);
    return {
      async *[Symbol.asyncIterator]() {
        while (true) {
          if (queue.length > 0) {
            yield queue.shift() as ScanStreamMessage;
            continue;
          }
          await new Promise<void>((resolve, reject) => {
            wake = resolve;
            fail = reject;
            opts.signal.addEventListener("abort", () => reject(new Error("aborted")), { once: true });
          });
        }
      },
    };
  };
  return {
    open,
    signals,
    push: async (m: ScanStreamMessage) => {
      queue.push(m);
      wake?.();
      await flush();
    },
    fail: async () => {
      fail?.(new Error("boom"));
      await flush();
    },
  };
}

beforeEach(() => vi.useFakeTimers());
afterEach(() => vi.useRealTimers());

describe("startProgressStream", () => {
  test("message then done closes the stream and reloads roots", async () => {
    const s = controlled();
    const reloadRoots = vi.fn();
    const seen: string[] = [];
    startProgressStream({
      api: { openStream: s.open },
      scanId: "s1",
      reloadRoots,
      isBusy: () => true,
      onMessage: (m) => seen.push(m.kind),
    });
    await flush();
    await s.push({ kind: "progress", percent: 10 });
    expect(reloadRoots).not.toHaveBeenCalled();
    await s.push({ kind: "done", status: "completed" });
    expect(seen).toEqual(["progress", "done"]);
    expect(reloadRoots).toHaveBeenCalledTimes(1);
    expect(s.signals[0].aborted).toBe(true);
    await vi.advanceTimersByTimeAsync(60000);
    expect(s.signals).toHaveLength(1);
  });

  test("dispose aborts the stream and clears the reconnect timer", async () => {
    const s = controlled();
    const dispose = startProgressStream({
      api: { openStream: s.open },
      scanId: "s1",
      reloadRoots: vi.fn(),
      isBusy: () => true,
    });
    await flush();
    await s.fail();
    expect(vi.getTimerCount()).toBe(1);
    dispose();
    expect(vi.getTimerCount()).toBe(0);
    await vi.advanceTimersByTimeAsync(60000);
    expect(s.signals).toHaveLength(1);

    const t = controlled();
    const stop = startProgressStream({
      api: { openStream: t.open },
      scanId: "s2",
      reloadRoots: vi.fn(),
      isBusy: () => true,
    });
    await flush();
    stop();
    expect(t.signals[0].aborted).toBe(true);
  });

  test("reconnects after backoff with the last event id", async () => {
    const calls: (string | undefined)[] = [];
    const s = controlled();
    const open: Open = (id, opts) => {
      calls.push(opts.lastEventId);
      return s.open(id, opts);
    };
    startProgressStream({ api: { openStream: open }, scanId: "s1", reloadRoots: vi.fn(), isBusy: () => true });
    await flush();
    await s.push({ kind: "event", id: "7", event: { seq: 7, ts: "t", kind: "log" } });
    await s.fail();
    await vi.advanceTimersByTimeAsync(999);
    expect(calls).toHaveLength(1);
    await vi.advanceTimersByTimeAsync(1);
    expect(calls).toEqual([undefined, "7"]);
  });

  test("five failures fall back to polling until the root is idle", async () => {
    const open: Open = () => ({
      async *[Symbol.asyncIterator]() {
        throw new Error("down");
      },
    });
    let busy = true;
    const reloadRoots = vi.fn();
    startProgressStream({ api: { openStream: open }, scanId: "s1", reloadRoots, isBusy: () => busy });
    await vi.advanceTimersByTimeAsync(1000 + 2000 + 4000 + 8000);
    expect(reloadRoots).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(5000);
    expect(reloadRoots).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(5000);
    expect(reloadRoots).toHaveBeenCalledTimes(2);
    busy = false;
    await vi.advanceTimersByTimeAsync(5000);
    expect(reloadRoots).toHaveBeenCalledTimes(3);
    await vi.advanceTimersByTimeAsync(30000);
    expect(reloadRoots).toHaveBeenCalledTimes(3);
  });

  test("job.updated and server.resync reload roots; others and disposed do not", async () => {
    const s = controlled();
    const reloadRoots = vi.fn();
    let listener: ((e: { type: string }) => void) | undefined;
    const unsubscribe = vi.fn();
    const dispose = startProgressStream({
      api: { openStream: s.open },
      scanId: "s1",
      reloadRoots,
      isBusy: () => true,
      subscribeEvents: (l) => {
        listener = l;
        return unsubscribe;
      },
    });
    listener?.({ type: "job.updated" });
    listener?.({ type: "server.resync" });
    listener?.({ type: "scan.progress" });
    expect(reloadRoots).toHaveBeenCalledTimes(2);
    dispose();
    expect(unsubscribe).toHaveBeenCalledTimes(1);
  });
});
