import type { IntelApi, IntelloginStatus } from "@bellucode/client";
import fc from "fast-check";
import { describe, expect, test } from "vitest";
import { createIntelState, INTEL_MESSAGE_TYPE, POPUP_TIMEOUT_MS, STATUS_POLL_MS, type IntelState } from "./intel";

// Feature: bellu-intel-login, Property 15: Banner state machine
// **Validates: Requirements 14.1, 14.2, 14.4, 14.5, 14.6**

const API_ORIGIN = "http://127.0.0.1:9";
const APP_ORIGIN = "http://localhost:1";
const STATES = new Set(["loading", "disconnected", "popup", "device", "connected", "failed"]);

type Kind = "status" | "connect" | "devStart" | "devPoll" | "disconnect";
type Ctx = "load" | "tick" | "msg" | "devCheck" | "none";

interface Call {
  kind: Kind;
  ctx: Ctx;
  gen: number;
  settled: boolean;
  resolve(v: unknown): void;
  reject(e: unknown): void;
}

/** What the test answered for a call; the model reads only this. */
type Resp =
  | { k: "connected"; email: string }
  | { k: "disconnected" }
  | { k: "revoked" }
  | { k: "error"; code: string }
  | { k: "connectOk"; blocked: boolean }
  | { k: "connectUnreachable" }
  | { k: "devStartOk"; userCode: string; uri: string; expiresIn: number }
  | { k: "poll"; result: string }
  | { k: "disconnectOk" };

interface Outcome {
  sel: number;
  blocked: boolean;
  code: string | undefined;
  expiresIn: number;
  interval: number;
  complete: boolean;
  shape: number;
}

type Act =
  | { t: "signIn" | "useCode" | "cancel" | "disconnect" | "load" }
  | { t: "resolve"; pick: number; out: Outcome }
  | { t: "tick"; extra: number }
  | { t: "msg"; origin: string; data: unknown };

const outcomeArb: fc.Arbitrary<Outcome> = fc.record({
  sel: fc.integer({ min: 0, max: 5 }),
  blocked: fc.boolean(),
  code: fc.constantFrom<string | undefined>(undefined, "boom", "callback_unreachable"),
  expiresIn: fc.constantFrom(0, 1, 30, 600),
  interval: fc.constantFrom(0, 1, 5),
  complete: fc.boolean(),
  shape: fc.integer({ min: 0, max: 2 }),
});

const originArb = fc.oneof(
  { weight: 4, arbitrary: fc.constantFrom(API_ORIGIN, APP_ORIGIN) },
  fc.constantFrom("http://evil.example", `${API_ORIGIN}.evil`, "", "null", "http://localhost:2"),
);
const dataArb = fc.oneof(
  { weight: 3, arbitrary: fc.constant({ type: INTEL_MESSAGE_TYPE }) },
  fc.constant({ type: "other" }),
  fc.constant(null),
  fc.constant("bellu-intel-connected"),
  fc.constant({}),
);

const actArb: fc.Arbitrary<Act> = fc.oneof(
  { weight: 3, arbitrary: fc.constantFrom<Act>({ t: "signIn" }, { t: "useCode" }) },
  fc.constantFrom<Act>({ t: "cancel" }, { t: "disconnect" }, { t: "load" }),
  { weight: 6, arbitrary: fc.record({ t: fc.constant("resolve" as const), pick: fc.nat(1000), out: outcomeArb }) },
  { weight: 4, arbitrary: fc.record({ t: fc.constant("tick" as const), extra: fc.constantFrom(0, 0, STATUS_POLL_MS, POPUP_TIMEOUT_MS + 1) }) },
  { weight: 3, arbitrary: fc.record({ t: fc.constant("msg" as const), origin: originArb, data: dataArb }) },
);

function statusOf(state: string, connected: boolean, email: string): IntelloginStatus {
  return { state, connected, email, name: "", intelUrl: "", keyLast4: "" };
}

function failure(code: string | undefined): Error {
  return code === undefined ? new Error("x") : Object.assign(new Error("x"), { body: { error: { code } } });
}

/** Reference model. Mirrors the documented transitions, not the implementation structure. */
class Model {
  state: IntelState = { type: "loading" };
  gen = 0;
  timer: null | "popup" | "device" = null;
  popupOpen = false;
  deadline = 0;
  expiresAt = 0;
  /** Starting a flow cancels the previous one. */
  begin() {
    this.gen++;
    this.timer = null;
    this.popupOpen = false;
  }
  /** A flow ends in a final state; its other in-flight calls become stale. */
  finish(next: IntelState) {
    this.state = next;
    this.gen++;
    this.timer = null;
    this.popupOpen = false;
  }
}

function makeHarness(opts: { intel: boolean }) {
  let t = 0;
  const queue: { at: number; fn: () => void }[] = [];
  const calls: Call[] = [];
  const popups: { closed: boolean }[] = [];
  let ctx: Ctx = "none";
  let nextBlocked = false;
  let handler: (e: { origin: string; data: unknown }) => void = () => {};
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
  const mk = <T>(kind: Kind): Promise<T> =>
    new Promise<T>((resolve, reject) => {
      calls.push({ kind, ctx, gen: -1, settled: false, resolve: resolve as (v: unknown) => void, reject });
    });
  const api: IntelApi = {
    status: () => mk("status"),
    connect: { start: () => mk("connect") },
    device: { start: () => mk("devStart"), poll: () => mk("devPoll") },
    disconnect: () => mk("disconnect"),
  };
  const s = createIntelState(opts.intel ? { intel: api } : {}, {
    timers,
    now: () => t,
    openPopup: () => {
      if (nextBlocked) return null;
      const p = { closed: false, close: () => void (p.closed = true) };
      popups.push(p);
      return p;
    },
    apiOrigin: API_ORIGIN,
    appOrigin: APP_ORIGIN,
    listen: (h) => ((handler = h), () => {}),
  });
  return {
    s,
    calls,
    queue,
    get t() {
      return t;
    },
    setCtx: (c: Ctx) => (ctx = c),
    openPopups: () => popups.filter((p) => !p.closed).length,
    send: (origin: string, data: unknown) => handler({ origin, data }),
    advance: (extra: number) => {
      const next = queue.shift();
      t = Math.max(t, next?.at ?? t) + extra;
      next?.fn();
    },
    /** Answers `call` according to its kind and the generated outcome. */
    respond(call: Call, o: Outcome, n: number): Resp {
      call.settled = true;
      const reject = (code: string | undefined): Resp => {
        call.reject(failure(code));
        return { k: "error", code: code ?? "error" };
      };
      switch (call.kind) {
        case "status": {
          if (o.sel === 3) return reject(o.code);
          if (o.sel === 1) {
            call.resolve(statusOf("disconnected", false, ""));
            return { k: "disconnected" };
          }
          if (o.sel === 2) {
            call.resolve(statusOf("revoked", false, ""));
            return { k: "revoked" };
          }
          const email = `u${n}@x.y`;
          // The banner accepts either the flag or the state string.
          call.resolve(statusOf(o.shape === 2 ? "other" : "connected", o.shape !== 1, email));
          return { k: "connected", email };
        }
        case "connect":
          if (o.sel <= 2) {
            nextBlocked = o.blocked;
            call.resolve({ url: "http://x/auth" });
            return { k: "connectOk", blocked: o.blocked };
          }
          if (o.sel === 3) {
            call.reject(failure("callback_unreachable"));
            return { k: "connectUnreachable" };
          }
          return reject(o.code === "callback_unreachable" ? "boom" : o.code);
        case "devStart": {
          if (o.sel === 5) return reject(o.code);
          const userCode = `C${n}`;
          call.resolve({
            userCode,
            verificationUri: `u${n}`,
            verificationUriComplete: o.complete ? `uc${n}` : "",
            expiresIn: o.expiresIn,
            interval: o.interval,
          });
          return { k: "devStartOk", userCode, uri: o.complete ? `uc${n}` : `u${n}`, expiresIn: o.expiresIn };
        }
        case "devPoll": {
          if (o.sel === 4) return reject(o.code);
          const result = ["pending", "pending", "connected", "denied", "expired", "pending"][o.sel] ?? "pending";
          call.resolve({ result });
          return { k: "poll", result };
        }
        case "disconnect":
          if (o.sel === 5) return reject(o.code);
          call.resolve({ upstreamRevoked: true });
          return { k: "disconnectOk" };
      }
    },
  };
}

const flush = async () => {
  for (let i = 0; i < 60; i++) await Promise.resolve();
};

/** Applies one step to the model and returns the call kinds the step must have issued. */
function step(m: Model, h: ReturnType<typeof makeHarness>, act: Act, resp: Resp | undefined, call: Call | undefined): Kind[] {
  switch (act.t) {
    case "load":
      m.begin();
      return ["status"];
    case "signIn":
      m.begin();
      return ["connect"];
    case "useCode":
      m.begin();
      return ["devStart"];
    case "disconnect":
      m.begin();
      return ["disconnect"];
    case "cancel":
      m.begin();
      m.state = { type: "disconnected" };
      return [];
    case "tick": {
      const kind = m.timer;
      m.timer = null;
      return kind === "popup" ? ["status"] : kind === "device" ? ["devPoll"] : [];
    }
    case "msg": {
      const valid = [API_ORIGIN, APP_ORIGIN].includes(act.origin) && (act.data as { type?: string } | null)?.type === INTEL_MESSAGE_TYPE;
      return valid && m.state.type === "popup" ? ["status"] : [];
    }
    case "resolve": {
      if (!call || !resp || call.gen !== m.gen) return []; // stale: dropped
      const now = h.t;
      const toDevice = (): Kind[] => ["devStart"];
      if (resp.k === "error") {
        if (call.kind === "status" && call.ctx === "load") m.finish({ type: "failed", reason: resp.code });
        else if (call.kind === "status" && call.ctx === "tick") popupPollMiss(m, now);
        else if (call.kind === "status" && call.ctx === "devCheck") m.finish({ type: "failed", reason: "error" });
        else if (call.kind === "status") return [];
        else m.finish({ type: "failed", reason: resp.code });
        return [];
      }
      switch (resp.k) {
        case "connectOk":
          if (resp.blocked) return toDevice();
          m.popupOpen = true;
          m.state = { type: "popup" };
          m.timer = "popup";
          m.deadline = now + POPUP_TIMEOUT_MS;
          return [];
        case "connectUnreachable":
          return toDevice();
        case "devStartOk":
          m.state = { type: "device", userCode: resp.userCode, uri: resp.uri, expiresAt: now + resp.expiresIn * 1000 };
          m.expiresAt = now + resp.expiresIn * 1000;
          m.timer = "device";
          return [];
        case "poll":
          if (resp.result === "connected") return ["status"];
          if (resp.result === "denied" || resp.result === "expired") m.finish({ type: "failed", reason: resp.result });
          else if (now >= m.expiresAt) m.finish({ type: "failed", reason: "expired" });
          else m.timer = "device";
          return [];
        case "disconnectOk":
          m.finish({ type: "disconnected" });
          return [];
        case "connected":
          m.finish({ type: "connected", email: resp.email });
          return [];
        case "disconnected":
        case "revoked": {
          const next: IntelState = resp.k === "revoked" ? { type: "disconnected", revoked: true } : { type: "disconnected" };
          if (call.ctx === "load") m.finish(next);
          else if (call.ctx === "tick") popupPollMiss(m, now);
          else if (call.ctx === "devCheck") m.finish({ type: "failed", reason: "error" });
          return [];
        }
      }
    }
  }
}

function popupPollMiss(m: Model, now: number) {
  if (now >= m.deadline) m.finish({ type: "disconnected" });
  else m.timer = "popup";
}

const out = (sel: number): Outcome => ({ sel, blocked: false, code: undefined, expiresIn: 30, interval: 1, complete: false, shape: 0 });
/** Popup flow with a poll and a message hint in flight; the hint connects first, the poll then reports "disconnected". */
const CONCURRENT_CHECKS: Act[] = [
  { t: "signIn" },
  { t: "resolve", pick: 0, out: out(0) },
  { t: "tick", extra: 0 },
  { t: "msg", origin: API_ORIGIN, data: { type: INTEL_MESSAGE_TYPE } },
  { t: "resolve", pick: 1, out: out(0) },
  { t: "resolve", pick: 0, out: out(1) },
];

describe("Feature: bellu-intel-login, Property 15: Banner state machine", () => {
  test("random event sequences match the model and keep the invariants", async () => {
    await fc.assert(
      fc.asyncProperty(fc.array(actArb, { minLength: 1, maxLength: 60 }), async (acts) => {
        const h = makeHarness({ intel: true });
        const m = new Model();
        const confirmed = new Set<string>();
        let n = 0;

        for (const act of acts) {
          const before = h.s.state();
          const callsBefore = h.calls.length;
          const queueBefore = h.queue.length;
          let call: Call | undefined;
          let resp: Resp | undefined;
          h.setCtx("none");

          if (act.t === "resolve") {
            const open = h.calls.filter((c) => !c.settled);
            if (open.length === 0) continue;
            call = open[act.pick % open.length];
            h.setCtx("devCheck");
            resp = h.respond(call, act.out, ++n);
            if (resp.k === "connected") confirmed.add(resp.email);
          }
          const expected = step(m, h, act, resp, call);

          // Drive the real object. Model first for tick/msg so ctx is right; real timer fires after.
          switch (act.t) {
            case "load":
              h.setCtx("load");
              void h.s.load();
              break;
            case "signIn":
              void h.s.signIn();
              break;
            case "useCode":
              void h.s.useCode();
              break;
            case "disconnect":
              void h.s.disconnect();
              break;
            case "cancel":
              h.s.cancel();
              break;
            case "tick":
              h.setCtx("tick");
              h.advance(act.extra);
              break;
            case "msg":
              h.setCtx("msg");
              h.send(act.origin, act.data);
              break;
          }
          await flush();

          // The model decided the step before the real object ran for resolve; for other actions it was
          // computed from the pre-step state, which is the same.
          const fresh = h.calls.slice(callsBefore);
          for (const c of fresh) c.gen = m.gen;
          expect(fresh.map((c) => c.kind)).toEqual(expected);

          const state = h.s.state();
          expect(state).toEqual(m.state);
          expect(STATES.has(state.type)).toBe(true);
          expect(h.queue.length).toBe(m.timer ? 1 : 0);
          expect(h.openPopups()).toBe(m.popupOpen ? 1 : 0);
          if (state.type === "connected") expect(confirmed.has(state.email)).toBe(true);
          if (act.t === "msg" && !([API_ORIGIN, APP_ORIGIN] as string[]).includes(act.origin)) {
            expect(state).toEqual(before);
            expect(fresh).toHaveLength(0);
            expect(h.queue.length).toBe(queueBefore);
          }
          if (state.type === "popup" || state.type === "device") {
            const alive = h.queue.length > 0 || h.calls.some((c) => !c.settled && c.gen === m.gen);
            expect(alive).toBe(true);
          }
        }
      }),
      { numRuns: 1000, examples: [[CONCURRENT_CHECKS]] },
    );
  });

  test("without api.intel every action leaves the banner unsupported", async () => {
    await fc.assert(
      fc.asyncProperty(fc.array(actArb, { maxLength: 20 }), async (acts) => {
        const h = makeHarness({ intel: false });
        for (const act of acts) {
          if (act.t === "signIn") await h.s.signIn();
          else if (act.t === "useCode") await h.s.useCode();
          else if (act.t === "cancel") h.s.cancel();
          else if (act.t === "disconnect") await h.s.disconnect();
          else if (act.t === "load") await h.s.load();
          else if (act.t === "msg") h.send(act.origin, act.data);
          expect(h.s.state()).toEqual({ type: "unsupported" });
        }
        expect(h.calls).toHaveLength(0);
      }),
      { numRuns: 100 },
    );
  });
});
