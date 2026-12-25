import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createRoot, createSignal } from "solid-js";
import { IMMEDIATE, INTERVAL_MS, MAX_SLICE, MIN_SLICE, createPacedText, nextLength } from "./paced-text";

describe("constants", () => {
  it("match the specified pacing values", () => {
    expect(IMMEDIATE).toBe(512);
    expect(INTERVAL_MS).toBe(24);
    expect(MIN_SLICE).toBeLessThan(MAX_SLICE);
  });
});

describe("nextLength", () => {
  it("returns the full length when backlog <= IMMEDIATE", () => {
    const text = "a".repeat(IMMEDIATE);
    expect(nextLength(text, 0)).toBe(text.length);
  });

  it("returns the full length when shown exceeds the text", () => {
    expect(nextLength("short", 100)).toBe(5);
  });

  it("ends on a word boundary when one exists in the slice range", () => {
    const text = "word ".repeat(400);
    const next = nextLength(text, 0);
    expect(next).toBeGreaterThan(0);
    expect(next).toBeLessThan(text.length);
    expect(/\s/.test(text[next])).toBe(true);
  });

  it("ends at the slice limit when there is no whitespace", () => {
    const text = "x".repeat(IMMEDIATE + 1000);
    const backlog = text.length;
    const slice = Math.min(MAX_SLICE, Math.max(MIN_SLICE, Math.ceil(backlog / 8)));
    expect(nextLength(text, 0)).toBe(slice);
  });

  it("always advances and never splits a surrogate pair", () => {
    const text = "😀".repeat(IMMEDIATE + 500);
    let shown = 0;
    while (shown < text.length) {
      const next = nextLength(text, shown);
      expect(next).toBeGreaterThan(shown);
      expect(next).toBeLessThanOrEqual(text.length);
      if (next < text.length) {
        const code = text.charCodeAt(next - 1);
        expect(code >= 0xd800 && code <= 0xdbff).toBe(false);
      }
      shown = next;
    }
  });
});

describe("createPacedText", () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  const big = "lorem ipsum ".repeat(300);

  it("shows full text at once when streaming with backlog <= 512", () => {
    createRoot((dispose) => {
      const [text] = createSignal("a".repeat(IMMEDIATE));
      const paced = createPacedText(text, () => true);
      expect(paced()).toBe(text());
      expect(vi.getTimerCount()).toBe(0);
      dispose();
    });
  });

  it("shows full text without pacing when not streaming", () => {
    createRoot((dispose) => {
      const paced = createPacedText(() => big, () => false);
      expect(paced()).toBe(big);
      expect(vi.getTimerCount()).toBe(0);
      dispose();
    });
  });

  it("reveals large backlog in 24 ms ticks until backlog <= 512", () => {
    createRoot((dispose) => {
      const paced = createPacedText(() => big, () => true);
      expect(paced()).toBe("");
      expect(vi.getTimerCount()).toBe(1);

      vi.advanceTimersByTime(INTERVAL_MS - 1);
      expect(paced()).toBe("");
      vi.advanceTimersByTime(1);
      const first = paced().length;
      expect(first).toBeGreaterThan(0);
      expect(first).toBeLessThan(big.length);
      expect(big.startsWith(paced())).toBe(true);

      vi.advanceTimersByTime(INTERVAL_MS);
      expect(paced().length).toBeGreaterThan(first);

      vi.advanceTimersByTime(INTERVAL_MS * 200);
      expect(paced()).toBe(big);
      expect(vi.getTimerCount()).toBe(0);
      dispose();
    });
  });

  it("shows full text and cancels the timer when streaming stops", () => {
    const [streaming, setStreaming] = createSignal(true);
    let paced!: () => string;
    const dispose = createRoot((d) => {
      paced = createPacedText(() => big, streaming);
      return d;
    });
    expect(vi.getTimerCount()).toBe(1);
    setStreaming(false);
    expect(paced()).toBe(big);
    expect(vi.getTimerCount()).toBe(0);
    dispose();
  });

  it("leaves no pending timers after dispose", () => {
    createRoot((dispose) => {
      createPacedText(() => big, () => true);
      expect(vi.getTimerCount()).toBe(1);
      dispose();
    });
    expect(vi.getTimerCount()).toBe(0);
  });

  it("handles replacement text shorter than what was shown", () => {
    const [text, setText] = createSignal(big);
    let paced!: () => string;
    const dispose = createRoot((d) => {
      paced = createPacedText(text, () => true);
      return d;
    });
    vi.advanceTimersByTime(INTERVAL_MS * 10);
    expect(paced().length).toBeGreaterThan(0);
    setText("short");
    expect(paced()).toBe("short");
    expect(vi.getTimerCount()).toBe(0);
    dispose();
  });
});
