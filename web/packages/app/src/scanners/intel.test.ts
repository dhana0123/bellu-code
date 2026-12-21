import type { IntelApi, IntelloginStatus } from "@bellucode/client";
import { describe, expect, test } from "vitest";
import { createIntelState, isIntelMessage } from "./intel";

const st = (state: string, connected = false): IntelloginStatus => ({ state, connected, email: "a@b.c", name: "", intelUrl: "", keyLast4: "" });

function harness(over: Partial<{ status: () => Promise<IntelloginStatus>; start: () => Promise<{ url: string }>; popup: () => unknown }> = {}) {
  let t = 0;
  const queue: { at: number; fn: () => void }[] = [];
  const timers = {
    setTimeout: (fn: () => void, ms: number) => {
      const h = { at: t + ms, fn };
      queue.push(h);
      return h;
    },
    clearTimeout: (h: unknown) => {
      const i = queue.indexOf(h as never);
      if (i >= 0) queue.splice(i, 1);
    },
  };
  const advance = async (ms: number) => {
    const end = t + ms;
    for (;;) {
      queue.sort((a, b) => a.at - b.at);
      const next = queue[0];
      if (!next || next.at > end) break;
      queue.shift();
      t = next.at;
      next.fn();
      await new Promise((r) => setTimeout(r, 0));
    }
    t = end;
  };
  let handler: (e: { origin: string; data: unknown }) => void = () => {};
  const api: IntelApi = {
    status: over.status ?? (async () => st("disconnected")),
    connect: { start: over.start ?? (async () => ({ url: "http://x/auth" })) },
    device: {
      start: async () => ({ expiresIn: 600, interval: 5, userCode: "ABCD", verificationUri: "u", verificationUriComplete: "uc" }),
      poll: async () => ({ result: "pending" }),
    },
    disconnect: async () => ({ upstreamRevoked: true }),
  };
  const s = createIntelState({ intel: api }, {
    timers,
    now: () => t,
    openPopup: (over.popup ?? (() => ({}))) as never,
    apiOrigin: "http://127.0.0.1:9",
    appOrigin: "http://localhost:1",
    listen: (h) => ((handler = h), () => {}),
  });
  return { s, api, advance, send: (origin: string, data: unknown) => handler({ origin, data }) };
}
const tick = () => new Promise((r) => setTimeout(r, 0));

describe("createIntelState", () => {
  test("unsupported without api.intel", () => {
    expect(createIntelState({}).state()).toEqual({ type: "unsupported" });
  });
  test("load maps revoked and connected", async () => {
    const h = harness({ status: async () => st("revoked") });
    await h.s.load();
    expect(h.s.state()).toEqual({ type: "disconnected", revoked: true });
  });
  test("popup polls status every 2 s until connected", async () => {
    let n = 0;
    const h = harness({ status: async () => (++n > 2 ? st("connected", true) : st("disconnected")) });
    await h.s.signIn();
    expect(h.s.state().type).toBe("popup");
    await h.advance(2000);
    expect(h.s.state().type).toBe("popup");
    await h.advance(4000);
    expect(h.s.state()).toEqual({ type: "connected", email: "a@b.c" });
  });
  test("popup times out after 10 minutes", async () => {
    const h = harness();
    await h.s.signIn();
    await h.advance(10 * 60 * 1000 + 2000);
    expect(h.s.state().type).toBe("disconnected");
  });
  test("blocked popup falls back to the device flow", async () => {
    const h = harness({ popup: () => null });
    await h.s.signIn();
    expect(h.s.state()).toMatchObject({ type: "device", userCode: "ABCD", uri: "uc" });
  });
  test("callback_unreachable falls back to the device flow", async () => {
    const err = Object.assign(new Error("x"), { body: { error: { code: "callback_unreachable" } } });
    const h = harness({ start: async () => Promise.reject(err) });
    await h.s.signIn();
    expect(h.s.state().type).toBe("device");
  });
  test("device denied ends in failed; cancel returns to disconnected", async () => {
    const h = harness({ popup: () => null });
    h.api.device.poll = async () => ({ result: "denied" });
    await h.s.signIn();
    await h.advance(5000);
    expect(h.s.state()).toEqual({ type: "failed", reason: "denied" });
    await h.s.useCode();
    h.s.cancel();
    expect(h.s.state().type).toBe("disconnected");
  });
  test("message hint triggers a status check only from accepted origins", async () => {
    let calls = 0;
    const h = harness({ status: async () => (++calls, st("connected", true)) });
    await h.s.signIn();
    h.send("http://evil", { type: "bellu-intel-connected" });
    await tick();
    expect(calls).toBe(0);
    h.send("http://127.0.0.1:9", { type: "bellu-intel-connected" });
    await tick();
    expect(h.s.state().type).toBe("connected");
  });
  test("isIntelMessage rejects wrong shape", () => {
    expect(isIntelMessage({ origin: "o", data: "x" }, ["o"])).toBe(false);
    expect(isIntelMessage({ origin: "o", data: null }, ["o"])).toBe(false);
  });
});
