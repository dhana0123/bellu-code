import type { Event, Message, MessageWithParts, PermissionRequest, SessionInfo } from "@bellucode/client";
import { batch } from "solid-js";
import { createStore, reconcile, unwrap } from "solid-js/store";
import {
  applyEvents,
  createFrameBatcher,
  deltaOnly,
  planDeltas,
  initialSessionsState,
  mergeStreamed,
  reduceSessions,
  type FrameScheduler,
  type SessionsState,
  withStreams,
} from "./reducers";

/** Store for the Sessions screens (home list, new session, chat). */
export function createSessionsStore(scheduler?: FrameScheduler) {
  const [state, setState] = createStore<SessionsState>(initialSessionsState());
  const set = (next: SessionsState) => setState(reconcile(next, { merge: true }));
  // Reads the raw state via unwrap so reducers see plain objects.
  const current = (): SessionsState => unwrap(state) as SessionsState;

  const isPlain = (v: unknown) => typeof v === "object" && v !== null && !Array.isArray(v);
  // A delta-only batch writes the changed text and stream entries by path, so untouched parts keep their identity.
  const applyDeltas = (events: Parameters<typeof planDeltas>[1]) => {
    const writes = planDeltas(current(), events);
    batch(() => {
      for (const w of writes) {
        const target = current().parts[w.messageId]?.[w.partIndex];
        if (target && isPlain(target.data)) setState("parts", w.messageId, w.partIndex, "data", "text" as never, w.text as never);
        else setState("parts", w.messageId, w.partIndex, w.part);
        if (w.streamed !== undefined) {
          if (current().streams) setState("streams", w.partId, w.streamed);
          else setState("streams", { [w.partId]: w.streamed });
        } else if (current().streams?.[w.partId] !== undefined) {
          setState("streams", w.partId, undefined as never);
          if (Object.keys(current().streams ?? {}).length === 0) setState("streams", undefined as never);
        }
      }
    });
  };
  const batcher = createFrameBatcher((events) => {
    if (deltaOnly(events)) applyDeltas(events);
    else set(applyEvents(reduceSessions, current(), events));
  }, scheduler);

  return {
    state,
    /** Queues a live event; it is applied within the next animation frame. */
    dispatch: (event: Event) => batcher.push(event),
    flush: batcher.flush,
    /** Replaces the session list with a fetched one. */
    loadSessions(list: readonly SessionInfo[]) {
      const prev = current();
      set({ ...prev, sessions: Object.fromEntries(list.map((s) => [s.id, s])), stale: false });
    },
    /** Replaces one session's messages and their parts with fetched ones. */
    loadMessages(sessionId: string, list: readonly MessageWithParts[]) {
      const prev = current();
      const messages: Message[] = list.map((m) => m.message).sort((a, b) => a.seq - b.seq);
      const parts = { ...prev.parts };
      const streams = { ...prev.streams };
      for (const old of prev.messages[sessionId] ?? []) {
        for (const p of prev.parts[old.id] ?? []) delete streams[p.id];
        delete parts[old.id];
      }
      for (const m of list) {
        // A part that is still streaming keeps the deltas the fetched copy does not hold yet.
        parts[m.message.id] = [...(m.parts ?? [])]
          .map((p) => {
            const merged = mergeStreamed(p, prev.streams);
            if (merged.streamed !== undefined) streams[p.id] = merged.streamed;
            return merged.part;
          })
          .sort((a, b) => a.ordinal - b.ordinal);
      }
      set(withStreams({ ...prev, messages: { ...prev.messages, [sessionId]: messages }, parts, stale: false }, streams));
    },
    /** Replaces the pending permission requests with fetched ones. */
    loadPermissions(list: readonly PermissionRequest[]) {
      set({ ...current(), permissions: Object.fromEntries(list.map((p) => [p.id, p])) });
    },
  };
}

export type SessionsStore = ReturnType<typeof createSessionsStore>;
