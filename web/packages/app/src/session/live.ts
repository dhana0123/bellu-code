import { createEffect, createSignal, on, onCleanup, type Accessor } from "solid-js";
import { useEvents } from "../events/provider";
import { createFrameBatcher } from "../state/reducers";
import { applyLiveEvent, initialLiveState, type LiveState } from "./logic/deltas";

/**
 * Transient state of the current session (tool calls still preparing, the pending retry and
 * the compaction status), kept from live events and batched once per animation frame.
 * It resets when the session changes.
 */
export function createSessionLive(sessionId: Accessor<string>): Accessor<LiveState> {
  const events = useEvents();
  const [live, setLive] = createSignal<LiveState>(initialLiveState());
  const batcher = createFrameBatcher((batch) =>
    setLive((cur) => batch.reduce((state, event) => applyLiveEvent(state, sessionId(), event), cur)),
  );
  const off = events.listen((event) => batcher.push(event));
  onCleanup(off);
  createEffect(on(sessionId, () => setLive(initialLiveState()), { defer: true }));
  return live;
}
