import { createRoot, createSignal } from "solid-js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createFileSearch, FILE_SEARCH_DELAY_MS, type FileFinder } from "./file-search";

const flush = () => Promise.resolve().then(() => Promise.resolve());

function setup(find: FileFinder["fs"]["find"], id: string | null = "s1") {
  const [query, setQuery] = createSignal("");
  const [session, setSession] = createSignal<string | null>(id);
  let state!: ReturnType<typeof createFileSearch>;
  const dispose = createRoot((d) => {
    state = createFileSearch({ fs: { find } }, session, query, () => 8);
    return d;
  });
  return { state, setQuery, setSession, dispose };
}

describe("createFileSearch", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it("is null without a session and makes no request", () => {
    const find = vi.fn();
    const t = setup(find, null);
    t.setQuery("abc");
    vi.advanceTimersByTime(500);
    expect(t.state()).toBeNull();
    expect(find).not.toHaveBeenCalled();
    t.dispose();
  });

  it("sends one request after 150 ms of quiet", async () => {
    const find = vi.fn(async () => ({ paths: ["src/a.ts"] }));
    const t = setup(find);
    t.setQuery("a");
    vi.advanceTimersByTime(100);
    t.setQuery("ab");
    vi.advanceTimersByTime(FILE_SEARCH_DELAY_MS - 1);
    expect(find).not.toHaveBeenCalled();
    expect(t.state()?.loading).toBe(true);
    vi.advanceTimersByTime(1);
    expect(find).toHaveBeenCalledTimes(1);
    expect(find).toHaveBeenCalledWith("s1", { query: "ab", limit: 8 });
    await flush();
    expect(t.state()).toEqual({ paths: ["src/a.ts"], loading: false, error: false });
    t.dispose();
  });

  it("drops a slow response for an older query", async () => {
    let resolveFirst!: (v: { paths: string[] }) => void;
    const find = vi
      .fn<FileFinder["fs"]["find"]>()
      .mockImplementationOnce(() => new Promise((r) => (resolveFirst = r)))
      .mockImplementationOnce(async () => ({ paths: ["new.ts"] }));
    const t = setup(find);
    t.setQuery("old");
    vi.advanceTimersByTime(FILE_SEARCH_DELAY_MS);
    t.setQuery("new");
    vi.advanceTimersByTime(FILE_SEARCH_DELAY_MS);
    await flush();
    resolveFirst({ paths: ["old.ts"] });
    await flush();
    expect(t.state()?.paths).toEqual(["new.ts"]);
    t.dispose();
  });

  it("keeps the last paths while loading and flags a failure", async () => {
    const find = vi
      .fn<FileFinder["fs"]["find"]>()
      .mockImplementationOnce(async () => ({ paths: ["a.ts"] }))
      .mockImplementationOnce(async () => Promise.reject(new Error("boom")));
    const t = setup(find);
    t.setQuery("a");
    vi.advanceTimersByTime(FILE_SEARCH_DELAY_MS);
    await flush();
    t.setQuery("b");
    expect(t.state()).toEqual({ paths: ["a.ts"], loading: true, error: false });
    vi.advanceTimersByTime(FILE_SEARCH_DELAY_MS);
    await flush();
    expect(t.state()?.error).toBe(true);
    expect(t.state()?.loading).toBe(false);
    t.dispose();
  });
});
