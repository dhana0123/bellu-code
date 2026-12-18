import { describe, expect, it } from "vitest";
import { homeLoad, PLACEHOLDER_WIDTHS, type LoadView } from "./load";

const run = (v: LoadView, ...events: Parameters<typeof homeLoad>[1][]) => events.reduce(homeLoad, v);
const start: LoadView = { status: "loading", since: 10, placeholder: false };

describe("homeLoad", () => {
  it("starts loading without placeholder", () => {
    expect(run(start, { type: "start", now: 10 })).toEqual(start);
  });
  it("shows placeholder only after placeholder-due, and reveals after it", () => {
    const p = run(start, { type: "placeholder-due" });
    expect(p).toEqual({ status: "loading", since: 10, placeholder: true });
    expect(run(p, { type: "loaded" })).toEqual({ status: "ready", reveal: true });
    expect(run(p, { type: "loaded" }, { type: "reveal-done" })).toEqual({ status: "ready", reveal: false });
  });
  it("does not reveal when loaded before the delay", () => {
    expect(run(start, { type: "loaded" })).toEqual({ status: "ready", reveal: false });
  });
  it("ignores a late placeholder-due once ready or failed", () => {
    const ready = run(start, { type: "loaded" });
    expect(run(ready, { type: "placeholder-due" })).toBe(ready);
    const err = run(start, { type: "failed", message: "boom" });
    expect(err).toEqual({ status: "error", message: "boom" });
    expect(run(err, { type: "placeholder-due" })).toBe(err);
  });
  it("restarts after an error", () => {
    expect(run({ status: "error", message: "x" }, { type: "start", now: 99 })).toEqual({ status: "loading", since: 99, placeholder: false });
  });
  it("defines six placeholder widths", () => {
    expect(PLACEHOLDER_WIDTHS).toEqual([56, 38, 66, 46, 30, 52]);
  });
});
