import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { buildResults, matchWords, moveActive, nextTab, rankSessions, TABS, words, type SessionItem, type Tab } from "./logic";

const word = fc.stringMatching(/^[a-c]{1,3}$/);
const session = fc.record({
  kind: fc.constant("session" as const),
  id: fc.uuid(),
  title: fc.array(word, { maxLength: 4 }).map((w) => w.join(" ")),
  project: word,
  updated: fc.integer({ min: 0, max: 1000 }),
});
const sessions = fc.uniqueArray(session, { selector: (s) => s.id, maxLength: 30 });
const query = fc.array(word, { maxLength: 3 }).map((w) => w.join(" "));
const limit = fc.integer({ min: 1, max: 40 });
const matches = (s: SessionItem, q: string) => matchWords(words(q), [s.title, s.project]);

describe("search logic properties", () => {
  // Property 1. Validates: Requirements 4.2
  it("every match contains every word", () => {
    fc.assert(fc.property(sessions, query, limit, (all, q, n) => rankSessions(all, q, n).every((s) => matches(s, q))));
  });

  // Property 2. Validates: Requirements 4.1, 4.2
  it("no match is dropped below the limit", () => {
    fc.assert(
      fc.property(sessions, query, limit, (all, q, n) => {
        expect(rankSessions(all, q, n)).toHaveLength(Math.min(n, all.filter((s) => matches(s, q)).length));
      }),
    );
  });

  // Property 3. Validates: Requirements 4.3
  it("title-prefix matches come first, newest first within each class", () => {
    fc.assert(
      fc.property(sessions, query.filter((q) => q !== ""), limit, (all, q, n) => {
        const out = rankSessions(all, q, n);
        const starts = (s: SessionItem) => s.title.toLowerCase().startsWith(q.toLowerCase());
        for (let i = 1; i < out.length; i++) {
          const [p, c] = [out[i - 1]!, out[i]!];
          expect(!starts(p) && starts(c)).toBe(false);
          if (starts(p) === starts(c)) expect(c.updated).toBeLessThanOrEqual(p.updated);
        }
      }),
    );
  });

  // Property 4. Validates: Requirements 4.1
  it("a blank query lists the n newest sessions", () => {
    fc.assert(
      fc.property(sessions, limit, (all, n) => {
        const got = rankSessions(all, "", n).map((s) => s.updated);
        const want = all.map((s) => s.updated).sort((a, b) => b - a).slice(0, n);
        expect(got).toEqual(want);
      }),
    );
  });

  // Properties 5 and 6. Validates: Requirements 3.2, 3.3
  it("tabs keep only their groups, in order, and no group is empty", () => {
    const files = fc.option(
      fc.record({ paths: fc.array(fc.string(), { maxLength: 5 }), loading: fc.boolean(), error: fc.boolean() }),
      { nil: null },
    );
    fc.assert(
      fc.property(fc.constantFrom<Tab>(...TABS), query, sessions, files, (tab, q, all, f) => {
        const groups = buildResults({ tab, query: q, projects: [], sessions: all, files: f, actions: [] });
        const order = ["projects", "sessions", "files", "actions"];
        const ks = groups.map((g) => g.key);
        if (tab !== "all") expect(ks.every((k) => k === tab)).toBe(true);
        expect([...ks].sort((a, b) => order.indexOf(a) - order.indexOf(b))).toEqual(ks);
        for (const g of groups) expect(g.items.length > 0 || g.message !== undefined || g.loading === true).toBe(true);
      }),
    );
  });

  // Property 7. Validates: Requirements 7.2, 3.4
  it("movement wraps and inverts", () => {
    fc.assert(
      fc.property(fc.integer({ min: 1, max: 50 }), fc.nat(), (count, seed) => {
        const i = seed % count;
        const down = moveActive(i, count, 1);
        expect(down).toBeGreaterThanOrEqual(0);
        expect(down).toBeLessThan(count);
        expect(moveActive(down, count, -1)).toBe(i);
      }),
    );
    fc.assert(
      fc.property(fc.constantFrom<Tab>(...TABS), fc.constantFrom<1 | -1>(1, -1), (t, step) => {
        let cur = t;
        for (let i = 0; i < TABS.length; i++) cur = nextTab(cur, step);
        expect(cur).toBe(t);
      }),
    );
  });
});
