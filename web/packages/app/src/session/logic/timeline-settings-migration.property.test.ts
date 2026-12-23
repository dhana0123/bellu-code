import fc from "fast-check";
import { describe, expect, it } from "vitest";
import {
  LEGACY_THINKING_KEY,
  SETTINGS_KEY,
  fromLegacy,
  migrate,
  type MigrationStorage,
} from "./timeline-settings";

// In-memory storage with the Storage semantics the migration relies on.
class MemoryStorage implements MigrationStorage {
  readonly map = new Map<string, string>();
  getItem(key: string): string | null {
    return this.map.has(key) ? this.map.get(key)! : null;
  }
  setItem(key: string, value: string): void {
    this.map.set(key, String(value));
  }
  removeItem(key: string): void {
    this.map.delete(key);
  }
}

// Legacy values: absent, the exact values, near misses, empty and arbitrary strings.
const legacyArb: fc.Arbitrary<string | null> = fc.oneof(
  fc.constant(null),
  fc.constant(""),
  fc.constantFrom("expanded", "collapsed", "hidden", "Expanded", " hidden", '"collapsed"'),
  fc.string(),
);

describe("timeline settings migration properties", () => {
  it("Property 26: Migration is idempotent", () => {
    // Feature: reasoning-timeline-parity, Property 26: Migration is idempotent
    // **Validates: Requirements 11.10**
    fc.assert(
      fc.property(legacyArb, fc.dictionary(fc.string(), fc.string(), { maxKeys: 3 }), (legacy, others) => {
        const ls = new MemoryStorage();
        for (const [k, v] of Object.entries(others)) {
          if (k !== SETTINGS_KEY && k !== LEGACY_THINKING_KEY) ls.setItem(k, v);
        }
        if (legacy !== null) ls.setItem(LEGACY_THINKING_KEY, legacy);

        const once = migrate(ls);
        const v1Once = ls.getItem(SETTINGS_KEY);
        const afterOnce = new Map(ls.map);

        // The first successful run writes v1 and removes the legacy key.
        expect(v1Once).not.toBeNull();
        expect(ls.getItem(LEGACY_THINKING_KEY)).toBeNull();
        expect(once).toEqual(fromLegacy(legacy));

        const twice = migrate(ls);

        // Running again changes neither the settings nor the storage.
        expect(twice).toEqual(once);
        expect(ls.getItem(SETTINGS_KEY)).toBe(v1Once);
        expect(ls.map).toEqual(afterOnce);
      }),
      { numRuns: 200 },
    );
  });
});
