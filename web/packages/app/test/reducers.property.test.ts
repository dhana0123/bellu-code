import type { Event, Message, Part, PermissionRequest, SessionInfo } from "@bellucode/client";
import fc from "fast-check";
import { describe, expect, it } from "vitest";
import {
  applyEvents,
  initialJobsState,
  initialSessionsState,
  reduceJobs,
  reduceSessions,
  SCAN_LINE_CAP,
} from "../src/state/reducers";
import { createJobsStore } from "../src/state/jobs";
import { createSessionsStore } from "../src/state/sessions";

// Feature: bellu-code-clean-rebuild, Property 47: Screen stores follow events
// **Validates: Requirements 16.9**

const SESSIONS = ["s0", "s1", "s2"];
const MESSAGES = ["m0", "m1", "m2", "m3"];
const PARTS = ["p0", "p1", "p2"];
const PERMS = ["r0", "r1", "r2"];
const JOBS = ["j0", "j1"];
const ROOTS = ["/a", "/b"];

const sessionInfo = (id: string, title: string, busy: boolean): SessionInfo => ({
  agent: "build",
  busy,
  cost: 0,
  id,
  project_id: "p",
  time_created: 1,
  time_updated: 2,
  title,
  tokens_input: 0,
  tokens_output: 0,
  tokens_cache_read: 0,
  tokens_cache_write: 0,
  title_auto: false,
});

// seq = index + 4 * variant is unique per (index, variant), so two messages never share a seq.
const message = (sid: string, mid: string, variant: number): Message => ({
  id: mid,
  role: "assistant",
  seq: MESSAGES.indexOf(mid) + MESSAGES.length * variant,
  session_id: sid,
  time_created: 1,
});

const part = (mid: string, pid: string, variant: number, text: string): Part => ({
  data: { text },
  id: `${mid}/${pid}`,
  message_id: mid,
  ordinal: PARTS.indexOf(pid) + PARTS.length * variant,
  session_id: "s0",
  time_created: 1,
  time_updated: 2,
  type: "text",
});

const arbSession = fc.constantFrom(...SESSIONS);
const arbVariant = fc.integer({ min: 0, max: 3 });
const arbText = fc.string({ maxLength: 6 });

const arbSessionEvent: fc.Arbitrary<Event> = fc.oneof(
  fc.tuple(arbSession, arbText, fc.boolean()).map(
    ([id, title, busy]) =>
      ({ type: "session.created", data: { session: sessionInfo(id, title, busy) } }) as unknown as Event,
  ),
  fc.tuple(arbSession, arbText, fc.boolean()).map(
    ([id, title, busy]) =>
      ({ type: "session.updated", data: { session: sessionInfo(id, title, busy) } }) as unknown as Event,
  ),
  arbSession.map((session_id) => ({ type: "session.deleted", data: { session_id } }) as Event),
  arbSession.map(
    (session_id) => ({ type: "session.idle", data: { session_id, outcome: "done", turn_id: "t" } }) as Event,
  ),
  fc.tuple(arbSession, arbText).map(
    ([session_id, msg]) =>
      ({
        type: "session.error",
        data: { session_id, error: { message: msg }, model_id: "m", provider_id: "p" },
      }) as unknown as Event,
  ),
  fc.tuple(arbSession, fc.constantFrom(...MESSAGES), arbVariant).map(
    ([sid, mid, v]) => ({ type: "message.updated", data: { message: message(sid, mid, v) } }) as Event,
  ),
  fc.tuple(fc.constantFrom(...MESSAGES), fc.constantFrom(...PARTS), arbVariant, arbText).map(
    ([mid, pid, v, text]) =>
      ({ type: "message.part.updated", data: { part: part(mid, pid, v, text) } }) as Event,
  ),
  fc.tuple(fc.constantFrom(...PERMS), arbSession).map(
    ([id, session_id]) =>
      ({ type: "permission.requested", data: { id, session_id, target: "t", tool: "bash" } }) as Event,
  ),
  fc.constantFrom(...PERMS).map(
    (id) => ({ type: "permission.replied", data: { id, reply: "reject", session_id: "s0" } }) as Event,
  ),
  fc.constant({ type: "server.resync", data: { oldest_id: 1 } } as unknown as Event),
  fc.constant({ type: "server.heartbeat", data: { time: "t" } } as Event),
);

const arbJobEvent: fc.Arbitrary<Event> = fc.oneof(
  fc.tuple(fc.constantFrom(...JOBS), fc.option(fc.constantFrom("scan", "build"), { nil: undefined }), fc.constantFrom("running", "done")).map(
    ([id, kind, status]) =>
      ({ type: "job.updated", data: { id, status, ...(kind ? { kind } : {}) } }) as Event,
  ),
  fc.tuple(fc.constantFrom(...ROOTS), arbText).map(
    ([root, line]) => ({ type: "scan.progress", data: { root, line } }) as Event,
  ),
  fc.constant({ type: "server.resync", data: { oldest_id: 1 } } as unknown as Event),
  fc.constant({ type: "server.heartbeat", data: { time: "t" } } as Event),
);

// ---- Reference models: Maps and linear scans, written independently of the reducers ----

class SessionsModel {
  sessions = new Map<string, SessionInfo>();
  messages = new Map<string, Map<string, Message>>();
  parts = new Map<string, Map<string, Part>>();
  permissions = new Map<string, PermissionRequest>();
  errors = new Map<string, unknown>();
  stale = false;

  apply(e: Event) {
    switch (e.type) {
      case "session.created":
      case "session.updated": {
        const s = e.data.session as SessionInfo;
        this.sessions.set(s.id, { ...s, busy: this.sessions.get(s.id)?.busy ?? false });
        break;
      }
      case "session.deleted": {
        const id = e.data.session_id;
        for (const mid of this.messages.get(id)?.keys() ?? []) this.parts.delete(mid);
        this.sessions.delete(id);
        this.messages.delete(id);
        this.errors.delete(id);
        for (const [pid, p] of [...this.permissions]) if (p.session_id === id) this.permissions.delete(pid);
        break;
      }
      case "session.idle": {
        const s = this.sessions.get(e.data.session_id);
        if (s) this.sessions.set(s.id, { ...s, busy: false });
        break;
      }
      case "session.error": {
        const s = this.sessions.get(e.data.session_id);
        if (s) this.sessions.set(s.id, { ...s, busy: false });
        this.errors.set(e.data.session_id, e.data.error);
        break;
      }
      case "message.updated": {
        const m = e.data.message;
        const bucket = this.messages.get(m.session_id) ?? new Map<string, Message>();
        bucket.set(m.id, m);
        this.messages.set(m.session_id, bucket);
        break;
      }
      case "message.part.updated": {
        const p = e.data.part;
        const bucket = this.parts.get(p.message_id) ?? new Map<string, Part>();
        bucket.set(p.id, p);
        this.parts.set(p.message_id, bucket);
        break;
      }
      case "permission.requested":
        this.permissions.set(e.data.id, e.data);
        break;
      case "permission.replied":
        this.permissions.delete(e.data.id);
        break;
      case "server.resync":
        this.stale = true;
        break;
    }
  }

  /** Normalized view comparable to the reducer state. */
  view() {
    const rec = <T>(m: Map<string, T>) => Object.fromEntries(m);
    return {
      sessions: rec(this.sessions),
      messages: Object.fromEntries(
        [...this.messages].map(([k, v]) => [k, [...v.values()].sort((a, b) => a.seq - b.seq)]),
      ),
      parts: Object.fromEntries(
        [...this.parts].map(([k, v]) => [k, [...v.values()].sort((a, b) => a.ordinal - b.ordinal)]),
      ),
      permissions: rec(this.permissions),
      errors: rec(this.errors),
      stale: this.stale,
    };
  }
}

class JobsModel {
  jobs = new Map<string, { id: string; kind?: string; status: string }>();
  lines = new Map<string, string[]>();
  stale = false;

  apply(e: Event) {
    if (e.type === "job.updated") {
      const kind = e.data.kind ?? this.jobs.get(e.data.id)?.kind;
      this.jobs.set(e.data.id, { id: e.data.id, status: e.data.status, ...(kind ? { kind } : {}) });
    } else if (e.type === "scan.progress") {
      const all = [...(this.lines.get(e.data.root) ?? []), e.data.line];
      this.lines.set(e.data.root, all.slice(Math.max(0, all.length - SCAN_LINE_CAP)));
    } else if (e.type === "server.resync") {
      this.stale = true;
    }
  }

  view() {
    return { jobs: Object.fromEntries(this.jobs), scanLines: Object.fromEntries(this.lines), stale: this.stale };
  }
}

/** Splits events into consecutive frames of the given sizes. */
const chunk = <T,>(items: readonly T[], sizes: readonly number[]): T[][] => {
  const out: T[][] = [];
  let i = 0;
  for (let n = 0; i < items.length; n++) {
    const size = Math.max(1, sizes[n % Math.max(1, sizes.length)] ?? 1);
    out.push(items.slice(i, i + size));
    i += size;
  }
  return out;
};

const arbSizes = fc.array(fc.integer({ min: 1, max: 6 }), { minLength: 1, maxLength: 5 });

describe("Property 47: Screen stores follow events", () => {
  it("sessions reducer equals the reference model for any event sequence", () => {
    fc.assert(
      fc.property(fc.array(arbSessionEvent, { maxLength: 60 }), (events) => {
        const model = new SessionsModel();
        events.forEach((e) => model.apply(e));
        expect(applyEvents(reduceSessions, initialSessionsState(), events)).toEqual(model.view());
      }),
      { numRuns: 200 },
    );
  });

  it("jobs reducer equals the reference model for any event sequence", () => {
    fc.assert(
      fc.property(fc.array(arbJobEvent, { maxLength: 60 }), (events) => {
        const model = new JobsModel();
        events.forEach((e) => model.apply(e));
        expect(applyEvents(reduceJobs, initialJobsState(), events)).toEqual(model.view());
      }),
      { numRuns: 200 },
    );
  });

  it("caps scan lines per root at SCAN_LINE_CAP, keeping the newest", () => {
    const events = Array.from(
      { length: SCAN_LINE_CAP + 25 },
      (_, i) => ({ type: "scan.progress", data: { root: "/a", line: `l${i}` } }) as Event,
    );
    const model = new JobsModel();
    events.forEach((e) => model.apply(e));
    const state = applyEvents(reduceJobs, initialJobsState(), events);
    expect(state.scanLines["/a"]).toHaveLength(SCAN_LINE_CAP);
    expect(state).toEqual(model.view());
    expect(state.scanLines["/a"]?.at(-1)).toBe(`l${SCAN_LINE_CAP + 24}`);
  });

  it("sessions store, fed event frames, equals the reference model", () => {
    fc.assert(
      fc.property(fc.array(arbSessionEvent, { maxLength: 40 }), arbSizes, (events, sizes) => {
        const store = createSessionsStore((flush) => flush());
        const model = new SessionsModel();
        for (const frame of chunk(events, sizes)) {
          // A manual scheduler would defer; here each push flushes, then frames are checked.
          frame.forEach((e) => store.dispatch(e));
          store.flush();
          frame.forEach((e) => model.apply(e));
          expect(JSON.parse(JSON.stringify(store.state))).toEqual(JSON.parse(JSON.stringify(model.view())));
        }
      }),
      { numRuns: 100 },
    );
  });

  it("jobs store, fed event frames, equals the reference model", () => {
    fc.assert(
      fc.property(fc.array(arbJobEvent, { maxLength: 40 }), arbSizes, (events, sizes) => {
        const store = createJobsStore((flush) => flush());
        const model = new JobsModel();
        for (const frame of chunk(events, sizes)) {
          frame.forEach((e) => store.dispatch(e));
          store.flush();
          frame.forEach((e) => model.apply(e));
          expect(JSON.parse(JSON.stringify(store.state))).toEqual(JSON.parse(JSON.stringify(model.view())));
        }
      }),
      { numRuns: 100 },
    );
  });

  it("batches one frame's events into a single in-order application", () => {
    const queued: Array<() => void> = [];
    const store = createSessionsStore((flush) => queued.push(flush));
    const created = { type: "session.created", data: { session: sessionInfo("s0", "a", false) } } as unknown as Event;
    const deleted = { type: "session.deleted", data: { session_id: "s0" } } as Event;
    store.dispatch(created);
    store.dispatch(deleted);
    store.dispatch(created);
    expect(queued).toHaveLength(1);
    expect(store.state.sessions["s0"]).toBeUndefined();
    queued[0]!();
    expect(store.state.sessions["s0"]?.title).toBe("a");
  });
});
