import fc from "fast-check";
import type { CveStatus } from "@bellucode/client";
import { createRoot } from "solid-js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createScannersStore, type ScannersApi } from "../src/scanners/store";

const runs = { numRuns: 100 };
const memory = () => ({ getItem: () => null, setItem: () => undefined });
const settle = () => vi.advanceTimersByTimeAsync(0);

beforeEach(() => vi.useFakeTimers());
afterEach(() => vi.useRealTimers());

interface Deferred<T> {
  promise: Promise<T>;
  resolve: (value: T) => void;
  reject: (reason: unknown) => void;
}
function deferred<T>(): Deferred<T> {
  let resolve!: (value: T) => void;
  let reject!: (reason: unknown) => void;
  const promise = new Promise<T>((a, b) => {
    resolve = a;
    reject = b;
  });
  return { promise, resolve, reject };
}

// Feature: scan-findings-parity, Property 8: A row sends at most one trigger request while busy
describe("Property 8: one trigger request per row while busy", () => {
  it("**Validates: Requirements 4.8, 4.9** only the first call sends a request and any response frees the row", async () => {
    await fc.assert(
      fc.asyncProperty(
        fc.integer({ min: 1, max: 8 }),
        fc.constantFrom("started", "skipped", "unavailable", "queue_full", "invalid", "failed"),
        async (calls, kind) => {
          const pending: Deferred<unknown>[] = [];
          const api = {
            scanners: async () => ({ items: [] }),
            roots: async () => ({ items: [{ path: "/p", status: "done", engines: [] }] }),
            startProject: () => {
              const d = deferred<unknown>();
              pending.push(d);
              return d.promise;
            },
          } as unknown as ScannersApi;
          await createRoot(async (dispose) => {
            try {
              const store = createScannersStore(api, memory());
              await store.load();
              const all = Array.from({ length: calls }, () => store.startRow("/p"));
              await settle();
              expect(pending).toHaveLength(1);
              expect(store.isStarting("/p")).toBe(true);
              if (kind === "started") pending[0]!.resolve({ scanId: "s1" });
              else if (kind === "skipped") pending[0]!.resolve({ skipped: true });
              else pending[0]!.reject(new Error("boom"));
              await Promise.all(all);
              await settle();
              expect(store.isStarting("/p")).toBe(false);
              void store.startRow("/p");
              await settle();
              expect(pending).toHaveLength(2);
              pending[1]!.reject(new Error("again"));
              await settle();
            } finally {
              dispose();
            }
          });
        },
      ),
      runs,
    );
  });
});

const cveArb = fc.record({
  dbInstalled: fc.boolean(),
  dataAgeHours: fc.integer({ min: 0, max: 500 }),
  stale: fc.boolean(),
  staleLimitHours: fc.integer({ min: 1, max: 100 }),
}) as unknown as fc.Arbitrary<CveStatus>;

// Feature: scan-findings-parity, Property 19: The latest overlapping load wins (CVE status half)
describe("Property 19: latest CVE status load wins", () => {
  it("**Validates: Requirements 9.5** applies only the result of the load started last, in either order", async () => {
    await fc.assert(
      fc.asyncProperty(
        cveArb,
        cveArb,
        fc.boolean(),
        fc.boolean(),
        fc.boolean(),
        async (first, second, firstFirst, firstFails, secondFails) => {
          const pending: Deferred<CveStatus>[] = [];
          const api = {
            scanners: async () => ({ items: [] }),
            roots: async () => ({ items: [] }),
            cveStatus: () => {
              const d = deferred<CveStatus>();
              pending.push(d);
              return d.promise;
            },
          } as unknown as ScannersApi;
          await createRoot(async (dispose) => {
            try {
              const store = createScannersStore(api, memory());
              void store.loadCve();
              void store.loadCve();
              expect(pending).toHaveLength(2);
              const answer = (i: number, data: CveStatus, fails: boolean) =>
                fails ? pending[i]!.reject(new Error("down")) : pending[i]!.resolve(data);
              if (firstFirst) {
                answer(0, first, firstFails);
                await settle();
                answer(1, second, secondFails);
              } else {
                answer(1, second, secondFails);
                await settle();
                answer(0, first, firstFails);
              }
              await settle();
              const state = store.cve();
              if (secondFails) {
                expect(state.type).toBe("failed");
                expect("data" in state ? state.data : undefined).toBeUndefined();
              } else {
                expect(state).toEqual({ type: "ready", data: second });
              }
            } finally {
              dispose();
            }
          });
        },
      ),
      runs,
    );
  });
});
