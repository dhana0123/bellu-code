import type { Event, Message, Part } from "@bellucode/client";
import { describe, expect, it } from "vitest";
import { applyEvents, initialSessionsState, reduceSessions } from "../../state/reducers";
import {
  applyLiveEvent,
  applyServerText,
  applyTextDelta,
  compactionText,
  initialLiveState,
  SHELL_OUTPUT_CAP,
  shellOutputFor,
  isSynthetic,
  preparingFor,
  retryText,
  syntheticLine,
} from "./deltas";

const part = (id: string, text: string, type = "text", message_id = "m"): Part => ({
  id, message_id, ordinal: 0, type, data: { text }, session_id: "s", time_created: 1, time_updated: 1,
});
const updated = (p: Part) => ({ type: "message.part.updated", data: { part: p } }) as Event;
const delta = (part_id: string, d: string, type = "text.delta") =>
  ({ type, data: { session_id: "s", message_id: "m", part_id, delta: d } }) as Event;
const textOf = (state: ReturnType<typeof initialSessionsState>, id = "p") =>
  (state.parts["m"]?.find((p) => p.id === id)?.data as { text?: string } | undefined)?.text;

describe("applyTextDelta and applyServerText", () => {
  it("starts tracking at the first delta, which the first commit already holds", () => {
    expect(applyTextDelta("he", undefined, "he")).toEqual({ text: "he", streamed: "he" });
    expect(applyTextDelta("he", "he", "llo")).toEqual({ text: "hello", streamed: "hello" });
  });
  it("does not track a part seen mid-stream", () => {
    expect(applyTextDelta("hello wor", undefined, "ld")).toEqual({ text: "hello wor" });
  });
  it("keeps a server text that is ahead and does not add a delta it already holds", () => {
    // The commit holds "hello" before the "llo" delta arrives.
    const afterCommit = applyServerText("hello", "he");
    expect(afterCommit).toEqual({ text: "hello", streamed: "he" });
    expect(applyTextDelta(afterCommit.text, afterCommit.streamed, "llo")).toEqual({ text: "hello", streamed: "hello" });
  });
  it("keeps deltas the server text does not hold yet", () => {
    expect(applyServerText("hel", "hello")).toEqual({ text: "hello", streamed: "hello" });
  });
  it("stops tracking and takes the server text when the two disagree", () => {
    expect(applyServerText("abc", "xyz")).toEqual({ text: "abc" });
    expect(applyTextDelta("abc", "ab", "z")).toEqual({ text: "abc" });
  });
});

describe("reduceSessions with deltas", () => {
  it("streams text into the open part without duplicating committed text", () => {
    const events = [
      updated(part("p", "He")),
      delta("p", "He"),
      delta("p", "llo"),
      updated(part("p", "Hello, wor")), // the commit is ahead of the deltas
      delta("p", ", "),
      delta("p", "wor"),
      delta("p", "ld"),
    ];
    const state = applyEvents(reduceSessions, initialSessionsState(), events);
    expect(textOf(state)).toBe("Hello, world");
    expect(state.streams).toEqual({ p: "Hello, world" });
  });
  it("streams reasoning parts the same way", () => {
    const state = applyEvents(reduceSessions, initialSessionsState(), [
      updated(part("r", "th", "reasoning")),
      delta("r", "th", "reasoning.delta"),
      delta("r", "ink", "reasoning.delta"),
    ]);
    expect(textOf(state, "r")).toBe("think");
  });
  it("ignores deltas of unknown parts and of non-text parts", () => {
    const tool = { ...part("t", "", "tool"), data: { tool: "read" } };
    const state = applyEvents(reduceSessions, initialSessionsState(), [delta("x", "a"), updated(tool), delta("t", "a")]);
    expect(state.parts["m"]).toEqual([tool]);
    expect(state.streams).toBeUndefined();
  });
  it("drops the stream when the message completes", () => {
    const done = { type: "message.updated", data: { message: { id: "m", role: "assistant", seq: 1, session_id: "s", time_created: 1, time_completed: 2 } } } as Event;
    const state = applyEvents(reduceSessions, initialSessionsState(), [updated(part("p", "a")), delta("p", "a"), delta("p", "b"), done]);
    expect(textOf(state)).toBe("ab");
    expect(state.streams).toBeUndefined();
  });
});

const ev = (type: string, data: Record<string, unknown>) => ({ type, data: { session_id: "s", ...data } }) as unknown as Event;

describe("applyLiveEvent", () => {
  it("shows a preparing call until its part arrives or its input ends", () => {
    let live = applyLiveEvent(initialLiveState(), "s", ev("tool.input.started", { message_id: "m", part_id: "t1", call_id: "c1", tool: "read" }));
    live = applyLiveEvent(live, "s", ev("tool.input.delta", { message_id: "m", part_id: "t1", call_id: "c1", delta: '{"pa' }));
    live = applyLiveEvent(live, "s", ev("tool.input.delta", { message_id: "m", part_id: "t1", call_id: "c1", delta: 'th":1}' }));
    expect(live.preparing).toEqual([{ partId: "t1", messageId: "m", callId: "c1", tool: "read", input: '{"path":1}' }]);
    expect(preparingFor(live.preparing, "m", [])).toHaveLength(1);
    expect(preparingFor(live.preparing, "m", [part("t1", "", "tool")])).toHaveLength(0);
    expect(applyLiveEvent(live, "s", updated(part("t1", "", "tool"))).preparing).toEqual([]);
    expect(applyLiveEvent(live, "s", ev("tool.input.ended", { message_id: "m", part_id: "t1", call_id: "c1" })).preparing).toEqual([]);
  });
  it("ignores other sessions and unrelated events, returning the same state", () => {
    const live = initialLiveState();
    expect(applyLiveEvent(live, "other", ev("session.retry", { message_id: "m", attempt: 1, delay_ms: 1, at: 1, error: null }))).toBe(live);
    expect(applyLiveEvent(live, "s", ev("session.updated", {}))).toBe(live);
  });
  it("shows the retry until the next step starts", () => {
    const live = applyLiveEvent(initialLiveState(), "s", ev("session.retry", { message_id: "m", attempt: 2, delay_ms: 4000, at: 10_000, error: { message: "rate limited" } }));
    expect(live.retry).toEqual({ attempt: 2, delayMs: 4000, at: 10_000, error: "rate limited" });
    expect(retryText(live.retry!, 6_500)).toBe("Retrying in 4s (attempt 2)…");
    expect(retryText(live.retry!, 20_000)).toBe("Retrying in 0s (attempt 2)…");
    expect(applyLiveEvent(live, "s", ev("step.started", { message_id: "m", step: 2, turn_id: "t" })).retry).toBeNull();
  });
  it("tracks compaction from start to end or failure", () => {
    const started = applyLiveEvent(initialLiveState(), "s", ev("compaction.started", { reason: "manual" }));
    expect(compactionText(started.compaction!)).toBe("Compacting the conversation…");
    const ended = applyLiveEvent(started, "s", ev("compaction.ended", { reason: "manual", message_id: "m" }));
    expect(compactionText(ended.compaction!)).toBe("Conversation compacted");
    expect(applyLiveEvent(ended, "s", ev("step.started", { message_id: "m", step: 1, turn_id: "t" })).compaction).toBeNull();
    const failed = applyLiveEvent(started, "s", ev("compaction.failed", { reason: "auto", error: { message: "too long" } }));
    expect(compactionText(failed.compaction!)).toBe("Compaction failed: too long");
    // A failure stays through the steps of the turn and clears at the next turn.
    expect(applyLiveEvent(failed, "s", ev("step.started", { message_id: "m", step: 1, turn_id: "t" })).compaction?.status).toBe("failed");
    expect(applyLiveEvent(failed, "s", ev("turn.started", { message_id: "m", turn_id: "t2" })).compaction).toBeNull();
  });
  it("clears preparing calls, the retry and a running compaction when the turn ends", () => {
    let live = applyLiveEvent(initialLiveState(), "s", ev("tool.input.started", { message_id: "m", part_id: "t1", call_id: "c1", tool: "read" }));
    live = applyLiveEvent(live, "s", ev("compaction.started", { reason: "auto" }));
    live = applyLiveEvent(live, "s", ev("session.retry", { message_id: "m", attempt: 1, delay_ms: 1, at: 1, error: "x" }));
    expect(applyLiveEvent(live, "s", ev("session.idle", { outcome: "aborted", turn_id: "t" }))).toEqual(initialLiveState());
  });
});

describe("synthetic messages", () => {
  const m = (synthetic?: true): Message => ({ id: "u", role: "user", seq: 1, session_id: "s", time_created: 1, ...(synthetic ? { synthetic } : {}) });
  it("detects runtime-written user messages", () => {
    expect(isSynthetic(m(true))).toBe(true);
    expect(isSynthetic(m())).toBe(false);
  });
  it("collapses the text to one line", () => {
    expect(syntheticLine([part("a", "Continue\n\n where   you stopped.")])).toBe("Continue where you stopped.");
    expect(syntheticLine([])).toBe("Added by Bellu");
  });
});

describe("shellOutput", () => {
  const out = (id: string, d: string) =>
    ({ type: "tool.output.delta", data: { session_id: "s", message_id: "m", part_id: id, delta: d } }) as Event;
  const apply = (events: Event[]) => events.reduce((st, e) => applyLiveEvent(st, "s", e), initialLiveState());
  it("appends deltas per part", () => {
    const st = apply([out("a", "he"), out("a", "llo"), out("b", "x")]);
    expect(shellOutputFor(st, "a")).toBe("hello");
    expect(shellOutputFor(st, "b")).toBe("x");
    expect(shellOutputFor(st, "none")).toBe("");
  });
  it("ignores other sessions", () => {
    const e = { type: "tool.output.delta", data: { session_id: "z", message_id: "m", part_id: "a", delta: "x" } } as Event;
    expect(applyLiveEvent(initialLiveState(), "s", e).shellOutput).toEqual({});
  });
  it("caps at 65536 bytes and keeps the tail", () => {
    const st = apply([out("a", "a".repeat(SHELL_OUTPUT_CAP)), out("a", "tail")]);
    const text = shellOutputFor(st, "a");
    expect(new TextEncoder().encode(text).length).toBe(SHELL_OUTPUT_CAP);
    expect(text.endsWith("atail")).toBe(true);
  });
  it("cap does not split a multibyte character", () => {
    const text = shellOutputFor(apply([out("a", "€".repeat(30000))]), "a");
    expect(new TextEncoder().encode(text).length).toBeLessThanOrEqual(SHELL_OUTPUT_CAP);
    expect(text).not.toContain("\uFFFD");
  });
  it("clears on message.part.updated and tool.input.ended for that part only", () => {
    const base = [out("a", "1"), out("b", "2")];
    expect(shellOutputFor(apply([...base, updated(part("a", "", "tool"))]), "a")).toBe("");
    const ended = apply([...base, { type: "tool.input.ended", data: { session_id: "s", message_id: "m", part_id: "a" } } as Event]);
    expect(ended.shellOutput).toEqual({ b: "2" });
  });
  it("clears on server.resync", () => {
    const st = apply([out("a", "1"), { type: "server.resync", data: {} } as Event]);
    expect(st.shellOutput).toEqual({});
  });
});
