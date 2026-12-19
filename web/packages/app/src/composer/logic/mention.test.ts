import fc from "fast-check";
import { describe, expect, test } from "vitest";
import { activeMention, groupBy, groupTargets, insertMention, type MentionTarget, moveActive, resolveMentions } from "./mention";

const runs = { numRuns: 200 };
const alphabet = ["a", "b", "@", " ", "\n", "/", "."];
const textArb = fc.array(fc.constantFrom(...alphabet), { maxLength: 20 }).map((a) => a.join(""));

describe("activeMention", () => {
  test("examples", () => {
    expect(activeMention("hi @fo", 6)).toEqual({ start: 3, query: "fo" });
    expect(activeMention("a@b", 3)).toBeNull();
    expect(activeMention("@a b", 4)).toBeNull();
  });

  // Feature: skills-mcp-context-composer-parity, Property 39: Mention detection matches the "no whitespace since @" rule
  // **Validates: Requirements 22.2**
  test("Property 39", () => {
    fc.assert(
      fc.property(textArb, fc.nat(30), (text, c) => {
        const caret = Math.min(c, text.length);
        const before = text.slice(0, caret);
        const at = before.lastIndexOf("@");
        const expected =
          at >= 0 && !/\s/.test(before.slice(at)) && (at === 0 || /\s/.test(text[at - 1]))
            ? { start: at, query: before.slice(at + 1) }
            : null;
        expect(activeMention(text, caret)).toEqual(expected);
      }),
      runs,
    );
  });
});

const labelArb = fc.stringMatching(/^[a-z][a-z/._]{0,6}$/);
const kindArb = fc.constantFrom("file", "session", "agent", "resource" as const);
const targetArb: fc.Arbitrary<MentionTarget> = fc.record({
  kind: kindArb,
  label: labelArb,
  value: fc.stringMatching(/^[a-z0-9]{1,6}$/),
  server: fc.constantFrom("s1", "s2", "s3"),
});

describe("insertMention and moveActive", () => {
  test("moveActive examples", () => {
    expect(moveActive(0, 3, "up")).toBe(2);
    expect(moveActive(2, 3, "down")).toBe(0);
    expect(moveActive(0, 0, "down")).toBe(0);
  });

  // Feature: skills-mcp-context-composer-parity, Property 41: Popup navigation wraps and selection inserts a well-formed mention
  // **Validates: Requirements 22.5**
  test("Property 41: navigation", () => {
    fc.assert(
      fc.property(fc.integer({ min: 1, max: 12 }), fc.array(fc.constantFrom("up", "down" as const), { maxLength: 40 }), (count, presses) => {
        let idx = 0;
        for (const p of presses) {
          const next = moveActive(idx, count, p);
          expect(next).toBe((((idx + (p === "down" ? 1 : -1)) % count) + count) % count);
          idx = next;
        }
      }),
      runs,
    );
  });

  // Feature: skills-mcp-context-composer-parity, Property 41: Popup navigation wraps and selection inserts a well-formed mention
  // **Validates: Requirements 22.5**
  test("Property 41: insertion", () => {
    fc.assert(
      fc.property(fc.stringMatching(/^[a-z ]{0,10}$/), fc.stringMatching(/^[a-z]{0,5}$/), fc.stringMatching(/^[a-z ]{0,10}$/), targetArb, (pre, query, post, t) => {
        const prefix = pre === "" || pre.endsWith(" ") ? pre : `${pre} `;
        const text = `${prefix}@${query}${post}`;
        const start = prefix.length;
        const caret = start + 1 + query.length;
        expect(activeMention(text, caret)?.start).toBe(start);
        const r = insertMention(text, start, caret, t);
        expect(r.text).toBe(`${prefix}@${t.label} ${post}`);
        expect(r.caret).toBe(start + t.label.length + 2);
        expect(activeMention(r.text, r.caret)).toBeNull();
      }),
      runs,
    );
  });
});

describe("resolveMentions", () => {
  test("longest label wins", () => {
    const known: MentionTarget[] = [
      { kind: "file", label: "src", value: "src" },
      { kind: "file", label: "src/a.ts", value: "src/a.ts" },
    ];
    expect(resolveMentions("see @src/a.ts now", known).files).toEqual([{ kind: "path", name: "src/a.ts", path: "src/a.ts" }]);
  });

  // Feature: skills-mcp-context-composer-parity, Property 42: Resolving mentions extracts refs without mutating the visible text
  // **Validates: Requirements 22.8**
  test("Property 42", () => {
    fc.assert(
      fc.property(
        fc.uniqueArray(targetArb, { selector: (t) => t.label, maxLength: 6 }),
        fc.array(fc.nat(5), { maxLength: 8 }),
        (known, picks) => {
          const chosen = known.length ? picks.map((p) => known[p % known.length]) : [];
          const text = chosen.map((t) => `word @${t.label} `).join("");
          const copy = text;
          const r = resolveMentions(text, known);
          expect(text).toBe(copy);
          expect(r.files.length + r.agents.length + r.sessions.length).toBe(chosen.length);
          expect(r.files.filter((f) => f.kind === "mcp").length).toBe(chosen.filter((t) => t.kind === "resource").length);
          expect(r.files.filter((f) => f.kind === "path").map((f) => f.path)).toEqual(chosen.filter((t) => t.kind === "file").map((t) => t.value));
          expect(r.agents).toEqual(chosen.filter((t) => t.kind === "agent").map((t) => t.value));
          expect(r.sessions).toEqual(chosen.filter((t) => t.kind === "session"));
          for (const f of r.files.filter((f) => f.kind === "mcp")) expect(f.server).toBeDefined();
        },
      ),
      runs,
    );
  });
});

describe("grouping", () => {
  test("groupTargets order and resource servers", () => {
    const g = groupTargets([
      { kind: "resource", label: "r", value: "u", server: "srv" },
      { kind: "agent", label: "a", value: "a" },
      { kind: "file", label: "f", value: "f" },
    ]);
    expect(g.map((x) => x.title)).toEqual(["Files", "Agents", "srv"]);
  });

  // Feature: skills-mcp-context-composer-parity, Property 20: Grouping preserves every item and keys it by its own group
  // **Validates: Requirements 11.5, 22.4**
  test("Property 20: groupBy", () => {
    fc.assert(
      fc.property(fc.array(fc.record({ k: fc.constantFrom("a", "b", "c", "d"), n: fc.nat() })), (items) => {
        const groups = groupBy(items, (i) => i.k);
        const flat = groups.flatMap((g) => g.items);
        const order = (x: typeof items) => [...x].sort((p, q) => p.k.localeCompare(q.k) || p.n - q.n);
        expect(order(flat)).toEqual(order(items));
        for (const g of groups) for (const i of g.items) expect(i.k).toBe(g.key);
        expect(new Set(groups.map((g) => g.key)).size).toBe(groups.length);
      }),
      runs,
    );
  });

  // Feature: skills-mcp-context-composer-parity, Property 20: Grouping preserves every item and keys it by its own group
  // **Validates: Requirements 11.5, 22.4**
  test("Property 20: groupTargets", () => {
    fc.assert(
      fc.property(fc.array(targetArb, { maxLength: 15 }), (targets) => {
        const groups = groupTargets(targets);
        const flat = groups.flatMap((g) => g.items);
        expect(flat.length).toBe(targets.length);
        for (const t of targets) expect(flat.filter((x) => x === t).length).toBe(targets.filter((x) => x === t).length);
        const titles: Record<string, string> = { file: "Files", session: "Sessions", agent: "Agents" };
        for (const g of groups) for (const t of g.items) expect(g.title).toBe(t.kind === "resource" ? (t.server ?? "Resources") : titles[t.kind]);
      }),
      runs,
    );
  });
});
