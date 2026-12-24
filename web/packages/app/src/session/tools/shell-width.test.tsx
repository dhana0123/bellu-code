import type { Part } from "@bellucode/client";
import { render } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { LiveContext } from "../live-context";
import { describePart } from "../parts";
import { rendererFor } from "./registry";
import type { ToolView } from "./types";

// Width cap follows the card width. Requirements 2.4, 2.5, 2.7.
const CHAR = 8;
const BIG = "x".repeat(5000);

function mkPart(): Part {
  return {
    id: "t", message_id: "m", ordinal: 0, type: "tool", session_id: "s", time_created: 1000, time_updated: 3000,
    data: { tool: "shell", status: "completed", input: { command: "ls" }, output: BIG },
  };
}
function mount() {
  const R = rendererFor("shell");
  const part = mkPart();
  const view = describePart(part) as ToolView;
  return render(() => (
    <LiveContext.Provider value={() => undefined}>
      <R part={part} view={view} sessionId="s" />
    </LiveContext.Provider>
  )).container;
}
const shown = (c: HTMLElement) => (c.querySelector("[data-shell-output]")?.textContent ?? "").length;

/** Mocks the font (distinct per test: the char width cache is module level) and the measuring span's width. */
function mockMeasure(font: string) {
  const realStyle = window.getComputedStyle.bind(window);
  vi.spyOn(window, "getComputedStyle").mockImplementation((el: Element, p?: string | null) => {
    const s = realStyle(el, p);
    return new Proxy(s, { get: (t, k) => (k === "font" ? font : Reflect.get(t, k)) }) as CSSStyleDeclaration;
  });
  vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(function (this: Element) {
    const w = this.textContent?.length === 100 ? 100 * CHAR : 0;
    return { width: w, height: 0, x: 0, y: 0, top: 0, left: 0, right: w, bottom: 0, toJSON() {} } as DOMRect;
  });
}

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  document.body.innerHTML = "";
});

describe("shell card width cap", () => {
  it("recomputes the collapsed preview on resize without remounting", async () => {
    mockMeasure("12px width-test-a");
    const observers: Array<{ cb: (e: unknown[]) => void; target?: Element }> = [];
    vi.stubGlobal(
      "ResizeObserver",
      class {
        rec: { cb: (e: unknown[]) => void; target?: Element };
        constructor(cb: (e: unknown[]) => void) {
          this.rec = { cb };
          observers.push(this.rec);
        }
        observe(t: Element) { this.rec.target = t; }
        disconnect() {}
        unobserve() {}
      },
    );
    const c = mount();
    const node = c.querySelector("[data-shell-output]");
    expect(observers.length).toBe(1);
    const resize = (width: number) => observers[0].cb([{ contentRect: { width } }]);
    const initial = shown(c);
    // 800px / 8px = 100 columns -> cap 10 * 92.
    resize(100 * CHAR);
    await Promise.resolve();
    const wide = shown(c);
    resize(40 * CHAR);
    await Promise.resolve();
    const narrow = shown(c);
    expect(wide).toBeGreaterThan(narrow);
    expect(narrow).toBeLessThan(initial);
    expect(c.querySelector("[data-shell-output]")).toBe(node);
    resize(200 * CHAR);
    await Promise.resolve();
    expect(shown(c)).toBeGreaterThan(wide);
    expect(c.querySelector("[data-shell-output]")).toBe(node);
  });

  it("uses 100 columns without ResizeObserver", () => {
    mockMeasure("12px width-test-b");
    vi.stubGlobal("ResizeObserver", undefined);
    const c = mount();
    const fallback = shown(c);
    expect(fallback).toBeGreaterThan(0);
    expect(fallback).toBeLessThanOrEqual(10 * 92 + 50);
    expect(fallback).toBeGreaterThanOrEqual(10 * 92 - 50);
  });
});
