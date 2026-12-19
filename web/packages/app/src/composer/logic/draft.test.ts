import fc from "fast-check";
import { afterEach, describe, expect, it, vi } from "vitest";
import { draftKey, loadDraft, saveDraft, type DraftStore } from "./draft";

function memStore(): DraftStore & { data: Map<string, string> } {
  const data = new Map<string, string>();
  return {
    data,
    getItem: (k) => data.get(k) ?? null,
    setItem: (k, v) => void data.set(k, v),
    removeItem: (k) => void data.delete(k),
  };
}

afterEach(() => vi.unstubAllGlobals());

describe("draft storage", () => {
  // Feature: skills-mcp-context-composer-parity, Property 49: Draft storage is a per-session round trip, and emptying deletes
  // **Validates: Requirements 25.1, 25.2, 25.3, 25.4, 25.6**
  it("round-trips per session and deletes on empty text", () => {
    fc.assert(
      fc.property(
        fc.tuple(fc.string({ minLength: 1 }), fc.string({ minLength: 1 })).filter(([a, b]) => a !== b),
        fc.string(),
        fc.string(),
        fc.stringMatching(/^[ \t\n]*$/),
        ([a, b], t1, t2, blank) => {
          const store = memStore();
          saveDraft(a, t1, store);
          saveDraft(b, t2, store);
          const keep = (t: string) => (t.trim() === "" ? undefined : t);
          expect(loadDraft(a, store)).toBe(keep(t1));
          expect(loadDraft(b, store)).toBe(keep(t2));
          saveDraft(a, "kept?", store);
          saveDraft(a, blank, store);
          expect(loadDraft(a, store)).toBeUndefined();
          expect(store.data.has(draftKey(a))).toBe(false);
          expect(loadDraft(b, store)).toBe(keep(t2));
        },
      ),
      { numRuns: 100 },
    );
  });

  // Requirements 25.5
  it("falls back to memory when storage throws", () => {
    const boom = () => {
      throw new DOMException("full", "QuotaExceededError");
    };
    const store: DraftStore = { getItem: boom, setItem: boom, removeItem: boom };
    saveDraft("s-fallback", "hello", store);
    expect(loadDraft("s-fallback", store)).toBe("hello");
    saveDraft("s-fallback", "  ", store);
    expect(loadDraft("s-fallback", store)).toBeUndefined();
  });

  it("falls back to memory when localStorage access throws", () => {
    vi.stubGlobal("window", {
      get localStorage(): Storage {
        throw new DOMException("denied", "SecurityError");
      },
    });
    expect(() => saveDraft("s-sec", "x")).not.toThrow();
    expect(loadDraft("s-sec")).toBe("x");
  });
});
