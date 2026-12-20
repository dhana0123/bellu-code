import fc from "fast-check";
import { createRoot } from "solid-js";
import { describe, expect, it } from "vitest";
import { createScannersStore, type ScanRoot, type ScannersApi } from "../src/scanners/store";

const runs = { numRuns: 100 };
const memory = () => ({ getItem: () => null, setItem: () => undefined });
const flush = () => new Promise((resolve) => setTimeout(resolve, 0));

function setup(initial: ScanRoot, answer: (value: boolean) => Promise<ScanRoot>) {
  const api = {
    scanners: async () => ({ items: [] }),
    roots: async () => ({ items: [initial] }),
    setAutoScan: async (_path: string, value: boolean) => answer(value),
  } as unknown as ScannersApi;
  return createRoot((dispose) => ({ store: createScannersStore(api, memory()), dispose }));
}

const rootArb = fc.record({
  path: fc.constant("/p"),
  status: fc.constantFrom("never", "done", "failed"),
  engines: fc.constant([]),
  autoScan: fc.option(fc.boolean(), { nil: undefined }),
}) as unknown as fc.Arbitrary<ScanRoot>;

// Feature: scan-findings-parity, Property 15: Auto-scan toggle is optimistic and reverts on failure
describe("Property 15: auto-scan toggle", () => {
  it("**Validates: Requirements 7.2, 7.3, 7.4** shows the value at once, keeps the server root, reverts on failure", async () => {
    await fc.assert(
      fc.asyncProperty(rootArb, fc.boolean(), fc.boolean(), fc.string({ minLength: 1 }), async (initial, value, fails, tag) => {
        let release: () => void = () => undefined;
        const gate = new Promise<void>((resolve) => (release = resolve));
        const server: ScanRoot = { ...initial, autoScan: value, lastTriggeredAt: tag };
        const { store, dispose } = setup(initial, async () => {
          await gate;
          if (fails) throw new Error("boom");
          return server;
        });
        try {
          await store.load();
          const pending = store.setAutoScan("/p", value);
          expect(store.roots()[0]?.autoScan).toBe(value);
          release();
          await pending;
          await flush();
          if (fails) {
            expect(store.roots()[0]?.autoScan).toBe(initial.autoScan);
            expect(store.rowMessages()["/p"]).toBeTruthy();
          } else {
            expect(store.roots()[0]).toEqual(server);
            expect(store.rowMessages()["/p"]).toBeUndefined();
          }
        } finally {
          dispose();
        }
      }),
      runs,
    );
  });
});
