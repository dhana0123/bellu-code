import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { EFFORTS, loadEffort, parseEffort, type PickStore } from "./picks";

// Store that records writes and holds nothing, so every key is absent.
function emptyStore() {
  const writes: string[] = [];
  const store: PickStore = {
    getItem: () => null,
    setItem: (k) => void writes.push(`set:${k}`),
    removeItem: (k) => void writes.push(`remove:${k}`),
  };
  return { store, writes };
}

// Arbitrary strings mixed with valid levels, near-misses (case, whitespace), and null/undefined.
const rawEffort = fc.oneof(
  fc.string(),
  fc.constantFrom(...EFFORTS),
  fc.constantFrom(...EFFORTS).map((e) => e.toUpperCase()),
  fc.constantFrom(...EFFORTS).map((e) => ` ${e}`),
  fc.constantFrom(null, undefined, ""),
);

let seq = 0;

describe("parseEffort (property)", () => {
  // Feature: reasoning-timeline-parity, Property 14: Stored effort parsing is total
  // **Validates: Requirements 1.5, 1.6**
  it("returns the input when it is exactly a level, else medium", () => {
    fc.assert(
      fc.property(rawEffort, (raw) => {
        const out = parseEffort(raw);
        expect(EFFORTS).toContain(out);
        const exact = typeof raw === "string" && (EFFORTS as readonly string[]).includes(raw);
        expect(out).toBe(exact ? raw : "medium");
      }),
      { numRuns: 200 },
    );
  });

  // Feature: reasoning-timeline-parity, Property 14: Stored effort parsing is total
  // **Validates: Requirements 1.5, 1.6**
  it("loadEffort for an absent key returns medium and never writes", () => {
    fc.assert(
      fc.property(fc.string({ minLength: 1 }), fc.string({ minLength: 1 }), (provider, model) => {
        const { store, writes } = emptyStore();
        // Unique key per run so the module's in-memory map cannot hold a value for it.
        const key = `p14-${seq++}-${provider}/${model}`;
        expect(loadEffort(key, store)).toBe("medium");
        expect(writes).toEqual([]);
      }),
      { numRuns: 200 },
    );
  });
});
