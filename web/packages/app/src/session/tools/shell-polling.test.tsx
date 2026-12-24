import type { Part } from "@bellucode/client";
import { cleanup, fireEvent, render } from "@solidjs/testing-library";
import { createSignal } from "solid-js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../../events/provider";
import { LiveContext } from "../live-context";
import { initialLiveState, type LiveState } from "../logic/deltas";
import { describePart } from "../parts";
import { rendererFor } from "./registry";
import type { ToolView } from "./types";

// Validates: Requirements 7.1-7.11

type Page = { output: string; cursor: number; size: number; truncated: boolean };

function mkPart(metadata: Record<string, unknown> = { status: "running", shellID: "sh1" }): Part {
  return {
    id: "t", message_id: "m", ordinal: 0, type: "tool", session_id: "s", time_created: 1000, time_updated: 3000,
    data: { tool: "shell", status: "completed", input: { command: "srv" }, output: "", metadata },
  };
}

function setup(pages: (id: string, cursor: number) => Page, part: Part = mkPart()) {
  const output = vi.fn((id: string, opts: { cursor?: number }) => Promise.resolve(pages(id, opts.cursor ?? 0)));
  const get = vi.fn(() => Promise.resolve({ status: "running" }));
  const kill = vi.fn(() => Promise.resolve());
  const client = { subscribe: () => () => {}, shell: { output, get, kill } } as unknown as BelluClient;
  const [live, setLive] = createSignal<LiveState>(initialLiveState());
  const exit = () => setLive((s) => ({ ...s, shells: { ...s.shells, sh1: "exited" } }));
  const R = rendererFor("shell");
  const view = describePart(part) as ToolView;
  const result = render(() => (
    <AppEventsProvider client={client}>
      <LiveContext.Provider value={live}>
        <R part={part} view={view} sessionId="s" />
      </LiveContext.Provider>
    </AppEventsProvider>
  ));
  return { ...result, output, get, kill, exit };
}

const expand = (c: HTMLElement) => fireEvent.click(c.querySelector("[data-shell-expand]")!);
const text = (c: HTMLElement) => c.querySelector("[data-shell-output]")?.textContent;
const tick = (ms: number) => vi.advanceTimersByTimeAsync(ms);
const steady = (): Page => ({ output: "", cursor: 0, size: 0, truncated: false });

describe("background shell card polling", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => {
    cleanup();
    vi.useRealTimers();
  });

  it("shows the Background badge", () => {
    const { container } = setup(steady);
    expect(container.querySelector("[data-shell-background]")?.textContent).toBe("Background");
  });

  it("makes no output request while collapsed", async () => {
    const { output } = setup(steady);
    await tick(3500);
    expect(output).not.toHaveBeenCalled();
  });

  it("requests output every second while expanded and running", async () => {
    const { container, output } = setup(steady);
    expand(container);
    await tick(0);
    const first = output.mock.calls.length;
    expect(first).toBeGreaterThanOrEqual(1);
    await tick(3000);
    expect(output.mock.calls.length).toBe(first + 3);
    expect(output.mock.calls[0]).toEqual(["sh1", { cursor: 0 }]);
  });

  it("appends paged output and sends the returned cursor next", async () => {
    const { container, output } = setup((_id, cursor) =>
      cursor === 0 ? { output: "hello", cursor: 5, size: 5, truncated: false } : steady(),
    );
    expand(container);
    await tick(1000);
    expect(text(container)).toBe("hello");
    expect(output.mock.calls.at(-1)).toEqual(["sh1", { cursor: 5 }]);
  });

  it("drains after shell.exited and then stops polling", async () => {
    const pages = [
      { output: "a", cursor: 1, size: 3, truncated: false },
      { output: "bc", cursor: 3, size: 3, truncated: false },
    ];
    let n = 0;
    const { container, output, exit } = setup(() => pages[Math.min(n++, 1)]);
    expand(container);
    await tick(0);
    exit();
    await tick(0);
    expect(text(container)).toBe("abc");
    const calls = output.mock.calls.length;
    await tick(5000);
    expect(output.mock.calls.length).toBe(calls);
    expect(container.querySelector("[data-shell-background]")).toBeNull();
    expect(container.querySelector("[data-shell-stop]")).toBeNull();
  });

  it("shows the omitted marker for a truncated page", async () => {
    const { container } = setup((_id, cursor) =>
      cursor === 0
        ? { output: "first", cursor: 5, size: 5, truncated: false }
        : { output: "tail", cursor: 99, size: 99, truncated: true },
    );
    expand(container);
    await tick(1000);
    expect(text(container)).toMatch(/^\[earlier output omitted\]\n/);
    expect(text(container)).toContain("tail");
  });

  it("stops requesting after unmount", async () => {
    const { container, output, unmount } = setup(steady);
    expand(container);
    await tick(1000);
    unmount();
    const calls = output.mock.calls.length;
    await tick(5000);
    expect(output.mock.calls.length).toBe(calls);
  });

  it("calls kill from the Stop button, shown only while expanded", async () => {
    const { container, kill } = setup(steady);
    expect(container.querySelector("[data-shell-stop]")).toBeNull();
    expand(container);
    await tick(0);
    fireEvent.click(container.querySelector("[data-shell-stop]")!);
    expect(kill).toHaveBeenCalledWith("sh1");
  });

  it("does not poll a foreground shell", async () => {
    const part = mkPart({});
    const { container, output } = setup(steady, part);
    await tick(3000);
    expect(output).not.toHaveBeenCalled();
    expect(container.querySelector("[data-shell-background]")).toBeNull();
  });
});
