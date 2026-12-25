import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createHighlightClient } from "./highlight-client";
import type { HighlightRequest } from "./highlight-protocol";

class FakeWorker {
  sent: HighlightRequest[] = [];
  terminated = false;
  private listeners: Record<string, ((e: any) => void)[]> = {};
  addEventListener(type: string, fn: (e: any) => void) {
    (this.listeners[type] ??= []).push(fn);
  }
  postMessage(m: HighlightRequest) {
    this.sent.push(m);
  }
  terminate() {
    this.terminated = true;
  }
  emit(type: string, e: unknown = {}) {
    for (const fn of this.listeners[type] ?? []) fn(e);
  }
  reply(data: unknown) {
    this.emit("message", { data });
  }
}

function setup(timeoutMs = 5000) {
  const worker = new FakeWorker();
  const create = vi.fn(() => worker as unknown as Worker);
  const fallback = vi.fn(async (code: string) => `fb:${code}`);
  const client = createHighlightClient({ create, fallback, timeoutMs });
  return { worker, create, fallback, client };
}

describe("highlight client", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it("matches responses by id", async () => {
    const { worker, client } = setup();
    const a = client.highlight("a", "ts");
    const b = client.highlight("b", "ts");
    expect(worker.sent.map((m) => m.id)).toEqual([1, 2]);
    worker.reply({ id: 2, html: "<b>" });
    worker.reply({ id: 1, html: "<a>" });
    expect(await a).toBe("<a>");
    expect(await b).toBe("<b>");
  });

  it("serves a repeated request from cache without messaging the worker", async () => {
    const { worker, client } = setup();
    const p = client.highlight("x", "go");
    worker.reply({ id: 1, html: "<x>" });
    await p;
    expect(await client.highlight("x", "go")).toBe("<x>");
    expect(worker.sent).toHaveLength(1);
  });

  it("falls back after the timeout and skips the worker afterwards", async () => {
    const { worker, fallback, client } = setup(5000);
    const p = client.highlight("slow", "ts");
    await vi.advanceTimersByTimeAsync(5000);
    expect(await p).toBe("fb:slow");
    expect(await client.highlight("next", "ts")).toBe("fb:next");
    expect(worker.sent).toHaveLength(1);
    expect(fallback).toHaveBeenCalledTimes(2);
  });

  it("falls back on a worker error event", async () => {
    const { worker, client } = setup();
    const p = client.highlight("e", "ts");
    worker.emit("error");
    expect(await p).toBe("fb:e");
    expect(await client.highlight("f", "ts")).toBe("fb:f");
    expect(worker.sent).toHaveLength(1);
  });

  it("falls back when the response carries an error", async () => {
    const { worker, client } = setup();
    const p = client.highlight("r", "ts");
    worker.reply({ id: 1, error: "boom" });
    expect(await p).toBe("fb:r");
  });

  it("falls back when no Worker exists", async () => {
    const fallback = vi.fn(async () => "fb");
    const client = createHighlightClient({ create: () => undefined, fallback });
    expect(await client.highlight("c", "ts")).toBe("fb");
    expect(await client.highlight("d", "ts")).toBe("fb");
    expect(fallback).toHaveBeenCalledTimes(2);
  });

  it("falls back when creating the worker throws", async () => {
    const fallback = vi.fn(async () => "fb");
    const client = createHighlightClient({
      create: () => {
        throw new Error("nope");
      },
      fallback,
    });
    expect(await client.highlight("c", "ts")).toBe("fb");
  });
});
