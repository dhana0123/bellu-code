import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { EMPTY_FILTERS } from "./filters";
import { SEVERITIES, STATUSES, type Finding } from "./model";
import { applyUpdate, createFindingsStore, type PageFetcher } from "./store";

const mk = (id: string, status: Finding["status"] = "open"): Finding => ({
  id,
  ruleId: "r",
  title: id,
  description: "",
  category: "c",
  type: "t",
  severity: SEVERITIES[0],
  status,
  assetId: "a",
  source: "s",
  firstSeen: "",
  lastSeen: "",
  occurrences: 1,
  evidence: [],
});

describe("findings list store properties", () => {
  // Feature: scan-findings-parity, Property 25: Findings list load/append preserves only the latest request's effect
  // **Validates: Requirements 14.4, 14.6, 14.8**
  it("only the latest request's response affects the rows, whatever the resolution order", async () => {
    await fc.assert(
      fc.asyncProperty(
        fc.array(fc.boolean(), { minLength: 1, maxLength: 6 }),
        fc.shuffledSubarray([0, 1, 2, 3, 4, 5], { minLength: 6, maxLength: 6 }),
        async (isLoad, order) => {
          const n = isLoad.length;
          const resolvers: ((p: { items: Finding[]; nextCursor?: string; truncated: boolean }) => void)[] = [];
          const fetcher: PageFetcher = () => new Promise((resolve) => resolvers.push(resolve));
          const store = createFindingsStore(fetcher);
          // Seed one current page with a cursor so `more` has something to append to.
          const seed = store.load(EMPTY_FILTERS);
          resolvers[0]!({ items: [mk("seed")], nextCursor: "c", truncated: false });
          await seed;
          resolvers.length = 0;
          const calls: Promise<void>[] = [];
          for (let i = 0; i < n; i++) {
            calls.push(isLoad[i] ? store.load(EMPTY_FILTERS) : store.more(EMPTY_FILTERS));
          }
          // `more` is a no-op without a cursor, so only fetched requests have resolvers.
          const pending = resolvers.length;
          const latest = pending - 1;
          const resolveOrder = order.filter((i) => i < pending);
          for (const i of resolveOrder) resolvers[i]!({ items: [mk(`r${i}`)], nextCursor: "c", truncated: false });
          await Promise.all(calls);
          const ids = store.rows().map((r) => r.id);
          // The latest request resolved last or earlier, but it alone decides: stale responses add nothing.
          expect(ids).not.toContain(undefined);
          for (let i = 0; i < latest; i++) expect(ids).not.toContain(`r${i}`);
          expect(ids).toContain(`r${latest}`);
        },
      ),
      { numRuns: 100 },
    );
  });

  // Feature: scan-findings-parity, Property 26: A status filter removes rows that no longer match after an update
  // **Validates: Requirements 16.10**
  it("an updated row stays exactly when the status filter is all or equals its new status", () => {
    const status = fc.constantFrom(...STATUSES);
    fc.assert(
      fc.property(
        fc.uniqueArray(fc.string({ minLength: 1 }), { minLength: 1, maxLength: 8 }),
        fc.nat(),
        status,
        fc.constantFrom("all" as const, ...STATUSES),
        (ids, pick, next, filter) => {
          const rows = ids.map((id) => mk(id, filter === "all" ? "open" : filter));
          const target = rows[pick % rows.length]!;
          const out = applyUpdate(rows, { ...target, status: next }, filter);
          const kept = out.some((r) => r.id === target.id);
          expect(kept).toBe(filter === "all" || next === filter);
          expect(out.filter((r) => r.id !== target.id)).toEqual(rows.filter((r) => r.id !== target.id));
        },
      ),
      { numRuns: 200 },
    );
  });
  it("the store drops an updated row that leaves the status filter", async () => {
    const store = createFindingsStore(async () => ({ items: [mk("a"), mk("b")], truncated: false }));
    await store.load({ ...EMPTY_FILTERS, status: "open" });
    store.update({ ...mk("a"), status: "resolved" }, { ...EMPTY_FILTERS, status: "open" });
    expect(store.rows().map((r) => r.id)).toEqual(["b"]);
  });
});
