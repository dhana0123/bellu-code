import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createRoot, createSignal } from "solid-js";
import {
  EMPTY_OUTPUT,
  SHELL_POLL_INTERVAL,
  createShellOutput,
  displayOutput,
  mergeShellOutput,
  type ShellOutputPage,
} from "./shell-output";

const page = (output: string, cursor: number, size = cursor, truncated = false): ShellOutputPage => ({
  output,
  cursor,
  size,
  truncated,
});

describe("mergeShellOutput", () => {
  it("appends output and stores the cursor", () => {
    const s = mergeShellOutput(EMPTY_OUTPUT, page("ab", 2, 5), 0, false);
    expect(s).toEqual({ text: "ab", cursor: 2, omitted: false, done: false });
  });
  it("marks omitted only when truncated after offset 0", () => {
    expect(mergeShellOutput(EMPTY_OUTPUT, page("a", 1, 1, true), 0, false).omitted).toBe(false);
    const s = mergeShellOutput(EMPTY_OUTPUT, page("a", 9, 9, true), 4, false);
    expect(s.omitted).toBe(true);
    expect(displayOutput(s)).toBe("[earlier output omitted]\na");
  });
  it("keeps the tail and flags omitted when over the limit", () => {
    const s = mergeShellOutput(EMPTY_OUTPUT, page("abcdef", 6), 0, false, 3);
    expect(s.text).toBe("def");
    expect(s.omitted).toBe(true);
  });
  it("is done only after exit with cursor reaching size", () => {
    expect(mergeShellOutput(EMPTY_OUTPUT, page("a", 1, 2), 0, true).done).toBe(false);
    expect(mergeShellOutput(EMPTY_OUTPUT, page("a", 2, 2), 0, false).done).toBe(false);
    expect(mergeShellOutput(EMPTY_OUTPUT, page("a", 2, 2), 0, true).done).toBe(true);
  });
});

describe("createShellOutput", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  function setup(opts: { id?: string; running?: boolean; active?: boolean }, fetch: (id: string, c: number) => Promise<ShellOutputPage>) {
    const [id, setId] = createSignal<string | undefined>("id" in opts ? opts.id : "s1");
    const [running, setRunning] = createSignal(opts.running ?? true);
    const [active, setActive] = createSignal(opts.active ?? true);
    let out!: ReturnType<typeof createShellOutput>;
    let dispose!: () => void;
    createRoot((d) => {
      dispose = d;
      out = createShellOutput({ id, running, active, fetch });
    });
    return { out, dispose, setId, setRunning, setActive };
  }

  it("polls immediately then every 1000 ms with the stored cursor while running and active", async () => {
    let n = 0;
    const fetch = vi.fn(async () => page("x", ++n));
    const t = setup({}, fetch);
    await vi.advanceTimersByTimeAsync(0);
    expect(fetch).toHaveBeenCalledTimes(1);
    expect(fetch).toHaveBeenLastCalledWith("s1", 0);
    await vi.advanceTimersByTimeAsync(SHELL_POLL_INTERVAL);
    expect(fetch).toHaveBeenCalledTimes(2);
    expect(fetch).toHaveBeenLastCalledWith("s1", 1);
    await vi.advanceTimersByTimeAsync(SHELL_POLL_INTERVAL);
    expect(fetch).toHaveBeenCalledTimes(3);
    expect(t.out.state().text).toBe("xxx");
    t.dispose();
  });

  it("makes no requests when collapsed", async () => {
    const fetch = vi.fn(async () => page("x", 1));
    const t = setup({ active: false }, fetch);
    await vi.advanceTimersByTimeAsync(5000);
    expect(fetch).not.toHaveBeenCalled();
    t.dispose();
  });

  it("makes no requests for a non-background shell (no id)", async () => {
    const fetch = vi.fn(async () => page("x", 1));
    const t = setup({ id: undefined }, fetch);
    await vi.advanceTimersByTimeAsync(5000);
    expect(fetch).not.toHaveBeenCalled();
    t.dispose();
  });

  it("drains remaining output after exit, then stops", async () => {
    const pages = [page("a", 1, 3), page("b", 2, 3), page("c", 3, 3)];
    let i = 0;
    const fetch = vi.fn(async () => pages[Math.min(i++, 2)]);
    const t = setup({}, fetch);
    await vi.advanceTimersByTimeAsync(0);
    t.setRunning(false);
    await vi.advanceTimersByTimeAsync(0);
    await vi.advanceTimersByTimeAsync(SHELL_POLL_INTERVAL);
    expect(t.out.state().text).toBe("abc");
    expect(t.out.state().done).toBe(true);
    const calls = fetch.mock.calls.length;
    await vi.advanceTimersByTimeAsync(5000);
    expect(fetch.mock.calls.length).toBe(calls);
    t.dispose();
  });

  it("stops after unmount and ignores late responses", async () => {
    let resolve!: (p: ShellOutputPage) => void;
    const fetch = vi.fn(() => new Promise<ShellOutputPage>((r) => (resolve = r)));
    const t = setup({}, fetch);
    await vi.advanceTimersByTimeAsync(0);
    expect(fetch).toHaveBeenCalledTimes(1);
    t.dispose();
    resolve(page("late", 4));
    await vi.advanceTimersByTimeAsync(5000);
    expect(t.out.state().text).toBe("");
    expect(fetch).toHaveBeenCalledTimes(1);
  });

  it("keeps output after a failed poll and retries next tick", async () => {
    let n = 0;
    const fetch = vi.fn(async () => {
      n++;
      if (n === 2) throw new Error("boom");
      return page(n === 1 ? "a" : "b", n === 1 ? 1 : 2);
    });
    const t = setup({}, fetch);
    await vi.advanceTimersByTimeAsync(0);
    await vi.advanceTimersByTimeAsync(SHELL_POLL_INTERVAL);
    expect(t.out.state().text).toBe("a");
    await vi.advanceTimersByTimeAsync(SHELL_POLL_INTERVAL);
    expect(fetch).toHaveBeenCalledTimes(3);
    expect(t.out.state().text).toBe("ab");
    t.dispose();
  });
});
