import type { Event, Part } from "@bellucode/client";
import { describe, expect, it } from "vitest";
import {
  applyEvents,
  deltaOnly,
  initialSessionsState,
  planDeltas,
  reduceSessions,
  type DeltaEvent,
  type DeltaWrite,
  type SessionsState,
} from "./reducers";

const part = (id: string, text: string, ordinal: number, type = "text"): Part => ({
  id, message_id: "m", ordinal, type, data: { text }, session_id: "s", time_created: 1, time_updated: 1,
});
const updated = (p: Part) => ({ type: "message.part.updated", data: { part: p } }) as Event;
const delta = (part_id: string, d: string, type = "text.delta") =>
  ({ type, data: { session_id: "s", message_id: "m", part_id, delta: d } }) as Event;

const base = (): SessionsState =>
  applyEvents(reduceSessions, initialSessionsState(), [updated(part("a", "he", 0)), delta("a", "he"), updated(part("r", "th", 1, "reasoning")), delta("r", "th", "reasoning.delta")]);

/** Applies the writes to a plain copy of the state, the way a store would. */
function applyPlan(state: SessionsState, writes: DeltaWrite[]): SessionsState {
  const copy = structuredClone(state);
  for (const w of writes) {
    (copy.parts[w.messageId]![w.partIndex]!.data as { text: string }).text = w.text;
    const streams = { ...(copy.streams ?? {}) };
    if (w.streamed === undefined) delete streams[w.partId];
    else streams[w.partId] = w.streamed;
    if (Object.keys(streams).length > 0) copy.streams = streams;
    else delete copy.streams;
  }
  return copy;
}

describe("deltaOnly", () => {
  it("accepts text and reasoning deltas only", () => {
    expect(deltaOnly([delta("a", "x"), delta("r", "y", "reasoning.delta")])).toBe(true);
    expect(deltaOnly([])).toBe(false);
  });
  it("rejects a mixed batch", () => {
    expect(deltaOnly([delta("a", "x"), updated(part("a", "x", 0))])).toBe(false);
  });
});

describe("planDeltas", () => {
  it("plans one write for one delta", () => {
    const writes = planDeltas(base(), [delta("a", "llo")] as DeltaEvent[]);
    expect(writes).toHaveLength(1);
    expect(writes[0]).toMatchObject({ messageId: "m", partIndex: 0, partId: "a", text: "hello", streamed: "hello" });
    expect(writes[0]!.part.data).toEqual({ text: "hello" });
  });
  it("folds many deltas on one part into one write", () => {
    const writes = planDeltas(base(), [delta("a", "l"), delta("a", "l"), delta("a", "o")] as DeltaEvent[]);
    expect(writes).toHaveLength(1);
    expect(writes[0]).toMatchObject({ text: "hello", streamed: "hello" });
  });
  it("plans a reasoning delta at the part's index", () => {
    const writes = planDeltas(base(), [delta("r", "ink", "reasoning.delta")] as DeltaEvent[]);
    expect(writes[0]).toMatchObject({ partIndex: 1, partId: "r", text: "think", streamed: "think" });
  });
  it("gives no write for an unknown part", () => {
    expect(planDeltas(base(), [delta("zz", "x")] as DeltaEvent[])).toEqual([]);
  });
  it("does not modify the state", () => {
    const state = base();
    const before = structuredClone(state);
    planDeltas(state, [delta("a", "llo")] as DeltaEvent[]);
    expect(state).toEqual(before);
  });
  it("equals the reducer for fixed batches", () => {
    const batches: Event[][] = [
      [delta("a", "llo")],
      [delta("a", "l"), delta("r", "i", "reasoning.delta"), delta("a", "lo"), delta("r", "nk", "reasoning.delta")],
      [delta("zz", "x"), delta("a", "llo"), delta("a", "")],
      [delta("a", "wrong")],
    ];
    for (const events of batches) {
      const state = base();
      expect(deltaOnly(events)).toBe(true);
      const planned = applyPlan(state, planDeltas(state, events as DeltaEvent[]));
      expect(planned).toEqual(applyEvents(reduceSessions, state, events));
    }
  });
});
