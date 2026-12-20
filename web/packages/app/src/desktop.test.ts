import { afterEach, describe, expect, it } from "vitest";
import { desktop, type BelluDesktop } from "./desktop";

describe("desktop()", () => {
  afterEach(() => {
    delete (globalThis as { belluDesktop?: BelluDesktop }).belluDesktop;
  });

  it("is undefined in a browser", () => {
    expect(desktop()).toBeUndefined();
  });

  it("returns the bridge the desktop app exposes", () => {
    const bridge = { platform: "darwin", version: "1.0.0" } as BelluDesktop;
    (globalThis as { belluDesktop?: BelluDesktop }).belluDesktop = bridge;
    expect(desktop()).toBe(bridge);
  });
});
