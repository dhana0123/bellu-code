import { describe, expect, it } from "vitest";
import { matchShortcut } from "./shortcuts";

const ev = (key: string, o: Partial<Record<"ctrlKey" | "metaKey" | "altKey" | "shiftKey", boolean>> = {}) => ({
  key, ctrlKey: false, metaKey: false, altKey: false, shiftKey: false, ...o,
});

describe("matchShortcut", () => {
  it("maps Ctrl on Linux", () => {
    expect(matchShortcut(ev("b", { ctrlKey: true }), "Linux")).toBe("home");
    expect(matchShortcut(ev("B", { ctrlKey: true, shiftKey: true }), "Linux")).toBe("sidebar");
    expect(matchShortcut(ev("F", { ctrlKey: true, shiftKey: true }), "Linux")).toBe("search");
    expect(matchShortcut(ev("k", { ctrlKey: true }), "Linux")).toBe("search");
    expect(matchShortcut(ev("k", { metaKey: true }), "MacIntel")).toBe("search");
  });
  it("maps Meta on macOS and ignores Ctrl there", () => {
    expect(matchShortcut(ev("b", { metaKey: true }), "MacIntel")).toBe("home");
    expect(matchShortcut(ev("b", { ctrlKey: true }), "MacIntel")).toBeNull();
  });
  it("rejects Alt, bare keys and other combos", () => {
    expect(matchShortcut(ev("b", { ctrlKey: true, altKey: true }), "Linux")).toBeNull();
    expect(matchShortcut(ev("b"), "Linux")).toBeNull();
    expect(matchShortcut(ev("f", { ctrlKey: true }), "Linux")).toBeNull();
    expect(matchShortcut(ev("k", { ctrlKey: true, shiftKey: true }), "Linux")).toBeNull();
  });
});
