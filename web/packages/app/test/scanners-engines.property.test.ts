import fc from "fast-check";
import { describe, expect, it } from "vitest";
import {
  ENGINES,
  availableEngines,
  estimateMs,
  selectedEngines,
  toggleEngine,
  totalMs,
  type Engine,
  type ScannerEntry,
  type ScanRoot,
} from "../src/scanners/engine-logic";

const runs = { numRuns: 100 };
const engine = fc.constantFrom<Engine>(...ENGINES);
const engineSet = fc.subarray([...ENGINES]).map((items) => items as readonly Engine[]);
const entry = fc.record({
  name: fc.constantFrom("bellu-scan", "other"),
  kind: fc.constantFrom("sbom", "vulnerability", "misconfiguration", "secret", "posture", "data_classification", "ai_inventory", "code", "unknown"),
}) as unknown as fc.Arbitrary<ScannerEntry>;
const root = fc.option(
  fc.record({
    path: fc.constant("/p"),
    status: fc.constantFrom("never", "queued", "running", "done", "failed"),
    engines: fc.array(
      fc.record({ name: fc.constantFrom(...ENGINES, "mystery"), status: fc.constantFrom("ran", "skipped", "failed") }),
      { maxLength: 8 },
    ),
  }) as unknown as fc.Arbitrary<ScanRoot>,
  { nil: undefined },
);

const isSubsequence = (items: readonly Engine[]) => {
  const indexes = items.map((item) => ENGINES.indexOf(item));
  return indexes.every((i, n) => i >= 0 && (n === 0 || indexes[n - 1]! < i));
};

describe("engine picker properties", () => {
  // Feature: scan-findings-parity, Property 3: Available engines are a fixed-order subsequence
  // **Validates: Requirements 3.2, 3.3**
  it("available engines keep picker order and default selection drops code", () => {
    fc.assert(
      fc.property(fc.array(entry, { maxLength: 6 }), root, (scanners, r) => {
        const available = availableEngines(scanners, r);
        expect(isSubsequence(available)).toBe(true);
        expect(selectedEngines(undefined, available)).toEqual(available.filter((e) => e !== "code"));
      }),
      runs,
    );
  });

  // Feature: scan-findings-parity, Property 4: Toggling an engine is its own inverse
  // **Validates: Requirements 3.4**
  it("toggling on then off, or off then on, restores the set in picker order", () => {
    fc.assert(
      fc.property(engineSet, engine, (set, e) => {
        const base = ENGINES.filter((item) => set.includes(item));
        if (!base.includes(e)) expect(toggleEngine(toggleEngine(base, e, true), e, false)).toEqual(base);
        else expect(toggleEngine(toggleEngine(base, e, false), e, true)).toEqual(base);
      }),
      runs,
    );
  });

  // Feature: scan-findings-parity, Property 6: Total duration grows monotonically with engine count
  // **Validates: Requirements 3.8**
  it("total is the sum of estimates and never shrinks when an engine is added", () => {
    fc.assert(
      fc.property(engineSet, engine, root, (set, extra, r) => {
        const total = totalMs(set, r);
        expect(total).toBe(set.reduce((sum, e) => sum + estimateMs(e, r), 0));
        const more = set.includes(extra) ? set : [...set, extra];
        expect(totalMs(more, r)).toBeGreaterThanOrEqual(total);
      }),
      runs,
    );
  });
});
