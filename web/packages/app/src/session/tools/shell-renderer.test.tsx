import type { Part } from "@bellucode/client";
import { fireEvent, render } from "@solidjs/testing-library";
import { createSignal } from "solid-js";
import { describe, expect, it } from "vitest";
import { LiveContext } from "../live-context";
import { initialLiveState, type LiveState } from "../logic/deltas";
import { describePart } from "../parts";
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
const cmd = (c: HTMLElement) => c.querySelector("[data-shell-command]") as HTMLElement | null;
const lines = (n: number) => Array.from({ length: n }, (_, i) => `l${i}`).join("\n");
describe("shell renderer", () => {
  it("shows the `$ ` command line only when finished", () => {
    const done = mount(mkPart("completed", "ok", { command: "make" }));
    expect(cmd(done)?.textContent).toBe("$ make");
    expect(cmd(done)?.className).toContain("text-foreground");
    const running = mount(mkPart("running", "", { command: "make" }));
    expect(cmd(running)?.textContent).toBe("make");
    expect(running.querySelector("[data-shell-spinner]")).not.toBeNull();
    expect(done.querySelector("[data-shell-spinner]")).toBeNull();
  });
  it("prefixes `cd <dir> && ` for a workdir other than '.'", () => {
    expect(cmd(mount(mkPart("completed", "", { command: "ls", workdir: "/tmp/x" })))?.textContent).toBe("$ cd /tmp/x && ls");
    expect(cmd(mount(mkPart("completed", "", { command: "ls", workdir: "." })))?.textContent).toBe("$ ls");
  });
  it("uses the warning token while awaiting permission", () => {
    const c = mount(mkPart("awaiting_permission", "", { command: "rm x" }));
    expect(cmd(c)?.className).toContain("text-warning");
    expect(c.querySelector("[data-shell-spinner]")?.getAttribute("class")).toContain("text-warning");
  });
  it("strips ANSI, trims and shows the output in muted-foreground", () => {
    const c = mount(mkPart("completed", "\x1b[31mboom\x1b[0m ok\n\n", { command: "make" }));
    expect(out(c)?.textContent).toBe("boom ok");
    expect(out(c)?.className).toContain("text-muted-foreground");
    expect(c.querySelector(".ansi-fg-red")).toBeNull();
    expect(c.querySelector("[data-shell-exit]")).toBeNull();
  });
  it("falls back to Generic on malformed input", () => {
    const c = mount(mkPart("completed", "x", "nope{"));
    expect(cmd(c)).toBeNull();
    expect(c.querySelector('[data-part="tool"]')).not.toBeNull();
  });
  it("shows live output while running and stored output once completed", () => {
    const [live] = createSignal(liveWith("live text"));
    expect(out(mount(mkPart("running", "", { command: "x" }), live))?.textContent).toBe("live text");
    expect(out(mount(mkPart("completed", "stored text", { command: "x" }), live))?.textContent).toBe("stored text");
  });
  it("shows 'Writing command…' with a spinner while streaming and muted when idle", () => {
    const streaming = mount(mkPart("streaming", "", {}));
    const w = streaming.querySelector("[data-shell-writing]") as HTMLElement;
    expect(w.textContent).toContain("Writing command…");
    expect(streaming.querySelector("[data-shell-spinner]")).not.toBeNull();
    const idle = mount(mkPart("completed", "", {}));
    const m = idle.querySelector("[data-shell-writing]") as HTMLElement;
    expect(m.textContent).toContain("Writing command…");
    expect(m.className).toContain("text-muted-foreground");
    expect(idle.querySelector("[data-shell-spinner]")).toBeNull();
  });
  it("shows no output while streaming", () => {
    expect(out(mount(mkPart("streaming", "late", { command: "x" })))).toBeNull();
  });
  it("collapses to the tail with '(N earlier lines)' and expands on click", () => {
    const c = mount(mkPart("completed", lines(30), { command: "x" }));
    const text = out(c)!.textContent!;
    expect(text).toMatch(/^\(\d+ earlier lines\)\n/);
    expect(text.endsWith("l29")).toBe(true);
    expect(text).not.toContain("l0\n");
    const earlier = Number(/^\((\d+) earlier/.exec(text)![1]);
    expect(text.split("\n").length - 1 + earlier).toBe(30);
    fireEvent.click(c.querySelector("[data-shell-expand]")!);
    expect(out(c)?.textContent).toBe(lines(30));
    fireEvent.click(c.querySelector("[data-shell-expand]")!);
    expect(out(c)?.textContent).toMatch(/earlier lines\)/);
  });
  it("does not offer expansion for short output", () => {
    expect(mount(mkPart("completed", "a\nb", { command: "x" })).querySelector("[data-shell-expand]")).toBeNull();
  });
  it("shows the Background badge and hides output until expanded", () => {
    const c = mount(mkPart("completed", "bg out", { command: "srv" }, { status: "running" }));
    expect(c.querySelector("[data-shell-background]")?.textContent).toBe("Background");
    expect(out(c)?.textContent).toBe("Click to show output");
    fireEvent.click(c.querySelector("[data-shell-expand]")!);
    expect(out(c)?.textContent).toBe("bg out");
  });
  it("shows a stopped shell's output muted and its notice in danger", () => {
    const part = mkPart("error", "", { command: "sleep 9" }, { interrupted: true, notice: "Command stopped." });
    (part.data as Record<string, unknown>).error = "partial\nCommand stopped.";
    const c = mount(part);
    expect(out(c)?.textContent).toBe("partial");
    expect(out(c)?.className).toContain("text-muted-foreground");
    const n = c.querySelector("[data-shell-notice]") as HTMLElement;
    expect(n.textContent).toBe("Command stopped.");
    expect(n.className).toContain("text-danger");
    expect(c.querySelector('[data-part="tool-error"]')).toBeNull();
  });
  it("shows a failed shell's error card only after a click on the Command failed toggle", () => {
    const part = mkPart("error", "", { command: "false" });
    (part.data as Record<string, unknown>).error = "bad";
    const c = mount(part);
    expect(c.querySelector('[data-part="tool-error"]')).toBeNull();
    expect(c.querySelector("[data-shell-error-toggle]")?.textContent).toBe("Command failed");
    fireEvent.click(c.querySelector("[data-error-toggle]")!);
    expect(c.querySelector('[data-part="tool-error"]')).not.toBeNull();
    fireEvent.click(c.querySelector("[data-error-toggle]")!);
    expect(c.querySelector('[data-part="tool-error"]')).toBeNull();
  });
  it("has no Command failed toggle for a failed shell with no error text", () => {
    const c = mount(mkPart("error", "", { command: "false" }));
    expect(c.querySelector("[data-error-toggle]")).toBeNull();
  });
});
