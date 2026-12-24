import fc from "fast-check";
import { createRoot } from "solid-js";
import { afterEach, describe, expect, it, vi } from "vitest";
import { SHELL_COLUMNS } from "./shell-display";
import { columnsFor, createShellColumns, monoCharWidth } from "./shell-measure";

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("columnsFor", () => {
  it("Property 3: Columns from measurement", () => {
    // Feature: timeline-opencode-followups, Property 3: Columns from measurement
    // Validates: Requirements 2.4, 2.7
    const pos = fc.double({ min: 0.001, max: 100000, noNaN: true });
    const bad = fc.constantFrom(0, -0, -1, -250.5, NaN, Infinity, -Infinity);
    fc.assert(
      fc.property(pos, pos, (w, c) => {
        expect(columnsFor(w, c)).toBe(Math.floor(w / c));
      }),
      { numRuns: 100 },
    );
    fc.assert(
      fc.property(fc.oneof(pos, bad), fc.oneof(pos, bad), (w, c) => {
        fc.pre(!(w > 0 && Number.isFinite(w) && c > 0 && Number.isFinite(c)));
        expect(columnsFor(w, c)).toBe(100);
      }),
      { numRuns: 100 },
    );
  });
});

function mockMeasure(font: string, perChar: number) {
  vi.spyOn(window, "getComputedStyle").mockReturnValue({ font } as CSSStyleDeclaration);
  return vi
    .spyOn(HTMLElement.prototype, "getBoundingClientRect")
    .mockReturnValue({ width: perChar * 100 } as DOMRect);
}

describe("monoCharWidth", () => {
  it("measures once per font and reuses it for every element", () => {
    // Validates: Requirements 2.6
    const rect = mockMeasure("14px test-font-once", 8);
    const a = document.createElement("div");
    const b = document.createElement("div");
    document.body.append(a, b);
    expect(monoCharWidth(a)).toBe(8);
    expect(monoCharWidth(b)).toBe(8);
    expect(monoCharWidth(a)).toBe(8);
    expect(rect).toHaveBeenCalledTimes(1);
    expect(a.children.length).toBe(0);
  });

  it("measures again for a different font", () => {
    const rect = mockMeasure("14px test-font-a", 7);
    const el = document.createElement("div");
    document.body.append(el);
    expect(monoCharWidth(el)).toBe(7);
    mockMeasure("16px test-font-b", 9);
    expect(monoCharWidth(el)).toBe(9);
    expect(rect).toHaveBeenCalledTimes(1);
  });

  it("returns 0 and does not cache an unmeasurable width", () => {
    const rect = mockMeasure("14px test-font-zero", 0);
    const el = document.createElement("div");
    document.body.append(el);
    expect(monoCharWidth(el)).toBe(0);
    expect(monoCharWidth(el)).toBe(0);
    expect(rect).toHaveBeenCalledTimes(2);
  });
});

describe("createShellColumns", () => {
  it("defaults to 100 columns", () => {
    expect(SHELL_COLUMNS).toBe(100);
  });

  it("stays at 100 without ResizeObserver", () => {
    // Validates: Requirements 2.7
    vi.stubGlobal("ResizeObserver", undefined);
    const el = document.createElement("div");
    createRoot((dispose) => {
      const columns = createShellColumns(() => el);
      expect(columns()).toBe(100);
      dispose();
    });
  });

  it("updates from a mocked ResizeObserver without a remount and disconnects on cleanup", async () => {
    // Validates: Requirements 2.4, 2.5
    let callback: ResizeObserverCallback = () => {};
    const disconnect = vi.fn();
    class FakeRO {
      constructor(cb: ResizeObserverCallback) {
        callback = cb;
      }
      observe() {}
      unobserve() {}
      disconnect = disconnect;
    }
    vi.stubGlobal("ResizeObserver", FakeRO);
    mockMeasure("14px test-font-columns", 8);
    const el = document.createElement("div");
    document.body.append(el);
    const resize = (width: number) =>
      callback([{ contentRect: { width } } as ResizeObserverEntry], {} as ResizeObserver);

    let columns!: () => number;
    let dispose!: () => void;
    createRoot((d) => {
      dispose = d;
      columns = createShellColumns(() => el);
    });
    await Promise.resolve();
    expect(columns()).toBe(100);
    resize(960);
    expect(columns()).toBe(120);
    resize(640);
    expect(columns()).toBe(80);
    resize(0);
    expect(columns()).toBe(100);
    dispose();
    expect(disconnect).toHaveBeenCalled();
  });
});
