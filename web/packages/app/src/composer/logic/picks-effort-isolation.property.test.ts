import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { EFFORTS, loadEffort, saveEffort, type Effort, type PickStore } from "./picks";

// picks.ts keeps failed writes in a module-level map, so every run uses a fresh key prefix
// to keep earlier runs from leaking into this one.
let run = 0;

function store(failing: boolean): PickStore {
  const data = new Map<string, string>();
  return {
    getItem: (k) => data.get(k) ?? null,
    setItem: (k, v) => {
      if (failing) throw new Error("QuotaExceededError");
      data.set(k, v);
    },
    removeItem: (k) => {
      if (failing) throw new Error("QuotaExceededError");
      data.delete(k);
    },
  };
}

const effort = fc.constantFrom<Effort>(...EFFORTS);
const modelKey = fc
  .tuple(fc.stringMatching(/^[a-z][a-z0-9-]{0,11}$/), fc.stringMatching(/^[a-z0-9][a-z0-9.:-]{0,15}$/))
  .map(([p, m]) => `${p}/${m}`);

describe("reasoning effort per-model isolation", () => {
  // Feature: reasoning-timeline-parity, Property 15: Saving one model's effort leaves the others alone
  // **Validates: Requirements 1.3, 1.8**
  it("saving one model's effort changes only that model's loaded effort", () => {
    fc.assert(
      fc.property(
        fc.uniqueArray(fc.tuple(modelKey, effort), { minLength: 1, maxLength: 8, selector: ([k]) => k }),
        fc.nat(),
        fc.boolean(),
        effort,
        fc.boolean(),
        (seeded, pick, targetIsNew, e, failing) => {
          const prefix = `run${run++}-`;
          const s = store(failing);
          const keys = seeded.map(([k]) => prefix + k);
          seeded.forEach(([, v], i) => saveEffort(keys[i], v, s));

          const target = targetIsNew ? `${prefix}new/model` : keys[pick % keys.length];
          const before = new Map(keys.map((k) => [k, loadEffort(k, s)]));

          saveEffort(target, e, s);

          expect(loadEffort(target, s)).toBe(e);
          for (const k of keys) if (k !== target) expect(loadEffort(k, s)).toBe(before.get(k));
        },
      ),
      { numRuns: 200 },
    );
  });
});
