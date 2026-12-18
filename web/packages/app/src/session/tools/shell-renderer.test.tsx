import type { Part } from "@bellucode/client";
import { fireEvent, render } from "@solidjs/testing-library";
import { createSignal } from "solid-js";
import { describe, expect, it } from "vitest";
import { LiveContext } from "../live-context";
import { initialLiveState, type LiveState } from "../logic/deltas";
import { describePart } from "../parts";
import { capLines, SHELL_LINE_CAP } from "./shell-renderer";
import { rendererFor } from "./registry";
import type { ToolView } from "./types";
function mkPart(status: string, output = "", input: unknown = { command: "ls" }, metadata?: Record<string, unknown>): Part {
  return {
    id: "t", message_id: "m", ordinal: 0, type: "tool", session_id: "s", time_created: 1000, time_updated: 3000,
    data: { tool: "shell", status, input, output, ...(metadata ? { metadata } : {}) },
  };
}
function mount(part: Part, live?: () => LiveState) {
  const R = rendererFor("shell");
  const view = describePart(part) as ToolView;
  return render(() => (
    <LiveContext.Provider value={live ?? (() => undefined)}>
      <R part={part} view={view} sessionId="s" />
    </LiveContext.Provider>
  )).container;
}
const liveWith = (text: string): LiveState => ({ ...initialLiveState(), shellOutput: { t: text } });
const out = (c: HTMLElement) => c.querySelector("[data-shell-output]") as HTMLElement | null;
function setMetrics(el: HTMLElement, m: { scrollTop: number; clientHeight: number; scrollHeight: number }) {
  for (const k of Object.keys(m) as (keyof typeof m)[]) Object.defineProperty(el, k, { configurable: true, writable: true, value: m[k] });
}
describe("shell renderer", () => {
  it("shows command, exit code and ANSI colour classes", () => {
    const c = mount(mkPart("completed", "\x1b[31mboom\x1b[0m ok", { command: "make" }, { exit: 2 }));
    expect(c.querySelector("[data-shell-command]")?.textContent).toBe("make");
    expect(c.querySelector("[data-shell-exit]")?.textContent).toBe("exit 2");
    expect(c.querySelector(".ansi-fg-red")?.textContent).toBe("boom");
    expect(out(c)?.textContent).toBe("boom ok");
  });
  it("falls back to Generic on malformed input", () => {
    const c = mount(mkPart("completed", "x", "nope{"));
    expect(c.querySelector("[data-shell-command]")).toBeNull();
    expect(c.querySelector('[data-part="tool"]')).not.toBeNull();
  });
  it("swaps from live to stored output when the part completes", () => {
    const [live] = createSignal(liveWith("live text"));
    const running = mount(mkPart("running"), live);
    expect(out(running)?.textContent).toBe("live text");
    expect(running.querySelector("[data-shell-elapsed]")).not.toBeNull();
    const done = mount(mkPart("completed", "stored text"), live);
    expect(out(done)?.textContent).toBe("stored text");
  });
  it("shows a running indicator before any output arrives", () => {
    const c = mount(mkPart("running"), () => initialLiveState());
    expect(c.querySelector("[data-shell-running]")).not.toBeNull();
  });
  it("auto-follows at the bottom and offers Follow output after scrolling away", () => {
    const c = mount(mkPart("running"), () => liveWith("a\nb"));
    const box = out(c)!;
    expect(c.querySelector("[data-shell-follow]")).toBeNull();
    setMetrics(box, { scrollTop: 0, clientHeight: 100, scrollHeight: 1000 });
    fireEvent.scroll(box);
    const btn = c.querySelector("[data-shell-follow]") as HTMLElement;
    expect(btn).not.toBeNull();
    fireEvent.click(btn);
    expect(box.scrollTop).toBe(1000);
    expect(c.querySelector("[data-shell-follow]")).toBeNull();
  });
  it("stays following when scrolled within the threshold", () => {
    const c = mount(mkPart("running"), () => liveWith("a"));
    const box = out(c)!;
    setMetrics(box, { scrollTop: 880, clientHeight: 100, scrollHeight: 1000 });
    fireEvent.scroll(box);
    expect(c.querySelector("[data-shell-follow]")).toBeNull();
  });
  it("caps output at the last 2000 lines and expands", () => {
    const text = Array.from({ length: SHELL_LINE_CAP + 5 }, (_, i) => `l${i}`).join("\n");
    const c = mount(mkPart("completed", text));
    expect(out(c)?.textContent?.split("\n").length).toBe(SHELL_LINE_CAP);
    expect(out(c)?.textContent?.startsWith("l5")).toBe(true);
    fireEvent.click(c.querySelector("[data-shell-expand]")!);
    expect(out(c)?.textContent?.split("\n").length).toBe(SHELL_LINE_CAP + 5);
  });
  it("capLines keeps short text intact", () => {
    expect(capLines("a\nb")).toEqual({ text: "a\nb", hidden: 0 });
  });
});
