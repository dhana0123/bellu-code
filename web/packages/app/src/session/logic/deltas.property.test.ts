// Feature: bellu-agent-parity, Property 34: Deltas add up to the part text
// Validates: Requirements 22.1, 22.2, 22.4
import type { Event, Part } from "@bellucode/client";
import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { initialSessionsState, reduceSessions } from "../../state/reducers";

const part = (text: string): Part => ({
  id: "p", message_id: "m", ordinal: 0, type: "text", data: { text }, session_id: "s", time_created: 1, time_updated: 1,
});
const commit = (text: string) => ({ type: "message.part.updated", data: { part: part(text) } }) as Event;
const delta = (d: string) => ({ type: "text.delta", data: { session_id: "s", message_id: "m", part_id: "p", delta: d } }) as Event;
const shown = (state: ReturnType<typeof initialSessionsState>) =>
  (state.parts["m"]?.find((p) => p.id === "p")?.data as { text?: string } | undefined)?.text ?? "";

describe("deltas property", () => {
  it("shows a prefix of the final text at every event and the full text at the end", () => {
    fc.assert(
      fc.property(
        fc.array(fc.string({ minLength: 1, maxLength: 6 }), { minLength: 1, maxLength: 12 }),
        fc.array(fc.boolean(), { minLength: 12, maxLength: 12 }),
        (chunks, commitAhead) => {
          const full = chunks.join("");
          // The first append commits the part with the first chunk, then its delta follows.
          const events: Event[] = [commit(chunks[0]!), delta(chunks[0]!)];
          let sent = chunks[0]!;
          for (let i = 1; i < chunks.length; i++) {
            sent += chunks[i]!;
            // A commit may hold text whose delta has not arrived yet.
            if (commitAhead[i]) events.push(commit(sent));
            events.push(delta(chunks[i]!));
          }
          let state = initialSessionsState();
          for (const ev of events) {
            state = reduceSessions(state, ev);
            expect(full.startsWith(shown(state))).toBe(true);
          }
          expect(shown(state)).toBe(full);
          state = reduceSessions(state, commit(full));
          expect(shown(state)).toBe(full);
        },
      ),
      { numRuns: 200 },
    );
  });
});

// Feature: reasoning-timeline-parity, Property 28: Reasoning delta reducer
// Validates: Requirements 7.3, 7.4
const reasoningPart = (text: string): Part => ({
  id: "r", message_id: "m", ordinal: 1, type: "reasoning", data: { text }, session_id: "s", time_created: 1, time_updated: 1,
});
const textPart: Part = {
  id: "t", message_id: "m", ordinal: 0, type: "text", data: { text: "answer" }, session_id: "s", time_created: 1, time_updated: 1,
};
const reasoningCommit = (text: string) => ({ type: "message.part.updated", data: { part: reasoningPart(text) } }) as Event;
const reasoningDelta = (partId: string, d: string) =>
  ({ type: "reasoning.delta", data: { session_id: "s", message_id: "m", part_id: partId, delta: d } }) as Event;
const partOf = (state: ReturnType<typeof initialSessionsState>, id: string) => state.parts["m"]?.find((p) => p.id === id);
const thinking = (state: ReturnType<typeof initialSessionsState>) =>
  (partOf(state, "r")?.data as { text?: string } | undefined)?.text ?? "";

describe("Property 28: reasoning delta reducer", () => {
  it("appends reasoning deltas by part id, ignores unknown ids, and ends on the stored text", () => {
    const unknownId = fc.string({ minLength: 1, maxLength: 4 }).filter((id) => id !== "r" && id !== "t");
    // Between chunks: optionally a snapshot that runs ahead of the deltas, and some unknown-id deltas.
    const gap = fc.record({
      snapshot: fc.boolean(),
      unknown: fc.array(fc.tuple(unknownId, fc.string({ minLength: 1, maxLength: 6 })), { maxLength: 3 }),
    });
    fc.assert(
      fc.property(
        fc.array(fc.string({ minLength: 1, maxLength: 6 }), { minLength: 1, maxLength: 12 }),
        fc.array(gap, { minLength: 12, maxLength: 12 }),
        (chunks, gaps) => {
          const full = chunks.join("");
          let state = reduceSessions(initialSessionsState(), { type: "message.part.updated", data: { part: textPart } } as Event);
          // The first append commits the part with the first chunk; its delta follows.
          state = reduceSessions(state, reasoningCommit(chunks[0]!));
          state = reduceSessions(state, reasoningDelta("r", chunks[0]!));
          let sent = chunks[0]!;
          for (let i = 1; i < chunks.length; i++) {
            const g = gaps[i]!;
            for (const [id, d] of g.unknown) {
              const before = state;
              state = reduceSessions(state, reasoningDelta(id, d));
              expect(state).toBe(before);
            }
            sent += chunks[i]!;
            if (g.snapshot) state = reduceSessions(state, reasoningCommit(sent));
            state = reduceSessions(state, reasoningDelta("r", chunks[i]!));
            expect(full.startsWith(thinking(state))).toBe(true);
          }
          expect(thinking(state)).toBe(full);
          // Unknown-id deltas never touched the other part of the message.
          expect(partOf(state, "t")).toEqual(textPart);
          state = reduceSessions(state, reasoningCommit(full));
          expect(thinking(state)).toBe(full);
        },
      ),
      { numRuns: 200 },
    );
  });
});
