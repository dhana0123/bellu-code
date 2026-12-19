import fc from "fast-check";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createLatestOnly } from "./latest-only";

beforeEach(() => vi.useFakeTimers());
afterEach(() => vi.useRealTimers());

describe("createLatestOnly", () => {
  it("fetches once, 150 ms after the last call", async () => {
    const fetch = vi.fn(async (q: string) => q);
    const run = createLatestOnly(fetch);
    const a = run("a");
    await vi.advanceTimersByTimeAsync(100);
    const b = run("ab");
    await vi.advanceTimersByTimeAsync(149);
    expect(fetch).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(1);
    expect(fetch).toHaveBeenCalledExactlyOnceWith("ab");
    expect(await a).toBeUndefined();
    expect(await b).toBe("ab");
  });

  it("discards the answer of a query superseded while in flight", async () => {
    const run = createLatestOnly((q: string) => new Promise<string>((r) => setTimeout(() => r(q), q === "a" ? 500 : 10)));
    const a = run("a");
    await vi.advanceTimersByTimeAsync(150);
    const b = run("b");
    await vi.advanceTimersByTimeAsync(1000);
    expect(await a).toBeUndefined();
    expect(await b).toBe("b");
  });

  it("rejects when the latest fetch fails", async () => {
    const run = createLatestOnly(async () => Promise.reject(new Error("boom")));
    const p = run("x").catch((e: Error) => e.message);
    await vi.advanceTimersByTimeAsync(150);
    expect(await p).toBe("boom");
  });

  // Feature: skills-mcp-context-composer-parity, Property 40: Only the latest mention query's answer is ever applied
  // **Validates: Requirements 22.3**
  it("Property 40: the applied answer is always the latest query's", async () => {
    await fc.assert(
      fc.asyncProperty(
        fc.array(fc.record({ gap: fc.integer({ min: 0, max: 300 }), latency: fc.integer({ min: 0, max: 600 }) }), { minLength: 1, maxLength: 8 }),
        async (calls) => {
          const run = createLatestOnly(
            (i: number) => new Promise<number>((r) => setTimeout(() => r(i), calls[i].latency)),
          );
          // The popup shows whichever answer was applied last; record applications in arrival order.
          let shown: number | undefined;
          const results: Promise<void>[] = [];
          for (let i = 0; i < calls.length; i++) {
            results.push(run(i).then((v) => void (v !== undefined && (shown = v))));
            await vi.advanceTimersByTimeAsync(calls[i].gap);
          }
          await vi.advanceTimersByTimeAsync(2000);
          await Promise.all(results);
          expect(shown).toBe(calls.length - 1);
        },
      ),
      { numRuns: 100 },
    );
  });
});
