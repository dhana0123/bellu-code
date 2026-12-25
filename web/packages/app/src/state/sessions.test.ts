import type { Event, Part } from "@bellucode/client";
import { describe, expect, it } from "vitest";
import { applyEvents, reduceSessions } from "./reducers";
import { createSessionsStore } from "./sessions";

const part = (id: string, text: string, ordinal: number): Part => ({
  id, message_id: "m", ordinal, type: "text", data: { text }, session_id: "s", time_created: 1, time_updated: 1,
});
const updated = (p: Part) => ({ type: "message.part.updated", data: { part: p } }) as Event;
const delta = (part_id: string, d: string) =>
  ({ type: "text.delta", data: { session_id: "s", message_id: "m", part_id, delta: d } }) as Event;
const manual = () => {
  const queue: Array<() => void> = [];
  return { schedule: (f: () => void) => void queue.push(f) };
};
const seed = (store: ReturnType<typeof createSessionsStore>, events: Event[]) => {
  for (const e of events) store.dispatch(e);
  store.flush();
};
const plain = (v: unknown) => JSON.parse(JSON.stringify(v));

describe("sessions store delta-only batches", () => {
  const initial = () => [updated(part("a", "he", 0)), updated(part("b", "x", 1)), delta("a", "he")];

  it("matches the reducer result and keeps other parts' identity", () => {
    const store = createSessionsStore(manual().schedule);
    seed(store, initial());
    const before = store.state.parts["m"]![1];
    const batch = [delta("a", "llo"), delta("a", "!"), delta("zzz", "ignored")];
    const expected = applyEvents(reduceSessions, plain(store.state), batch);
    batch.forEach(store.dispatch);
    store.flush();
    expect(plain(store.state)).toEqual(plain(expected));
    expect(store.state.parts["m"]![1]).toBe(before);
  });

  it("drops the streams key when a batch leaves nothing streaming", () => {
    const store = createSessionsStore(manual().schedule);
    seed(store, [updated(part("a", "he", 0))]);
    expect(store.state.streams).toBeUndefined();
    seed(store, [delta("a", "he")]);
    expect(store.state.streams).toEqual({ a: "he" });
  });

  it("does not replace state with reconcile-style whole-tree writes", () => {
    const store = createSessionsStore(manual().schedule);
    seed(store, initial());
    const messages = store.state.parts;
    const partA = store.state.parts["m"]![0];
    seed(store, [delta("a", "llo")]);
    expect(store.state.parts).toBe(messages);
    expect(store.state.parts["m"]![0]).toBe(partA);
    expect((store.state.parts["m"]![0]!.data as { text: string }).text).toBe("hello");
  });

  it("falls back to the reducer for mixed batches", () => {
    const store = createSessionsStore(manual().schedule);
    seed(store, initial());
    const batch = [delta("a", "llo"), updated(part("c", "new", 2))];
    const expected = applyEvents(reduceSessions, plain(store.state), batch);
    seed(store, batch);
    expect(plain(store.state)).toEqual(plain(expected));
  });

  it("replaces a part whose data is not an object", () => {
    const store = createSessionsStore(manual().schedule);
    const odd = { ...part("a", "", 0), data: undefined } as unknown as Part;
    seed(store, [updated(odd), delta("a", "hi")]);
    const expected = applyEvents(reduceSessions, applyEvents(reduceSessions, plain(createSessionsStore().state), [updated(odd)]), [delta("a", "hi")]);
    expect(plain(store.state)).toEqual(plain(expected));
  });
});
