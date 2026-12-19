import fc from "fast-check";
import { describe, expect, test } from "vitest";
import { createHistory, HISTORY_KEY, HISTORY_MAX, initialState, step } from "./history";

const memStore = () => {
  const m = new Map<string, string>();
  return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v) };
};

describe("history", () => {
  test("up stashes, goes older, stops at oldest; down restores", () => {
    let r = step(initialState(["a", "b"]), "up", "draft");
    expect(r.text).toBe("b");
    r = step(r.state, "up", "b");
    expect(r.text).toBe("a");
    r = step(r.state, "up", "a");
    expect(r.text).toBe("a");
    r = step(r.state, "down", "a");
    expect(r.text).toBe("b");
    r = step(r.state, "down", "b");
    expect(r.text).toBe("draft");
  });
  test("storage failure falls back to memory", () => {
    const h = createHistory({ getItem: () => { throw new Error("x"); }, setItem: () => { throw new Error("x"); } });
    h.push("hi");
    expect(h.entries()).toEqual(["hi"]);
  });
  test("persists under key", () => {
    const s = memStore();
    createHistory(s).push("hi");
    expect(JSON.parse(s.getItem(HISTORY_KEY)!)).toEqual(["hi"]);
    expect(createHistory(s).entries()).toEqual(["hi"]);
  });
});

// Feature: skills-mcp-context-composer-parity, Property 47: History navigation stays in bounds and restores the stash exactly
// **Validates: Requirements 24.1, 24.2**
test("Property 47: navigation stays in bounds and restores the stash", () => {
  fc.assert(
    fc.property(
      fc.array(fc.string(), { minLength: 1, maxLength: 20 }),
      fc.string(),
      fc.array(fc.constantFrom<"up" | "down">("up", "down"), { maxLength: 60 }),
      (entries, draft, dirs) => {
        let state = initialState(entries);
        let text = draft;
        let browsing = false;
        for (const d of dirs) {
          const r = step(state, d, text);
          state = r.state;
          text = r.text;
          if (d === "up") browsing = true;
          if (browsing && state.stash !== null) {
            expect(state.index).toBeGreaterThanOrEqual(0);
            expect(state.index).toBeLessThan(entries.length);
            expect(text).toBe(entries[state.index]);
          } else if (browsing && state.stash === null) {
            expect(text).toBe(draft);
            browsing = false;
          }
        }
        // walking all the way down always restores the original draft
        for (let i = 0; i <= entries.length && state.stash !== null; i++) {
          const r = step(state, "down", text);
          state = r.state;
          text = r.text;
        }
        if (browsing) expect(text).toBe(draft);
      },
    ),
    { numRuns: 100 },
  );
});

// Feature: skills-mcp-context-composer-parity, Property 48: The prompt history buffer is a capped, de-duplicated-adjacent queue
// **Validates: Requirements 24.3, 24.4**
test("Property 48: capped and adjacent-deduplicated", () => {
  fc.assert(
    fc.property(fc.array(fc.string({ minLength: 1, maxLength: 3 }), { maxLength: 300 }), (sent) => {
      const h = createHistory(memStore());
      const model: string[] = [];
      for (const t of sent) {
        h.push(t);
        if (model[model.length - 1] !== t) model.push(t);
      }
      const got = h.entries();
      expect(got.length).toBeLessThanOrEqual(HISTORY_MAX);
      expect(got).toEqual(model.slice(-HISTORY_MAX));
      for (let i = 1; i < got.length; i++) expect(got[i]).not.toBe(got[i - 1]);
    }),
    { numRuns: 100 },
  );
});
