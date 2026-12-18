import { type Accessor, createEffect, createSignal, on } from "solid-js";
import { useClient } from "../events/provider";
import { describeError } from "../shell/errors";
import { applyFeedback, type FeedbackState, type FeedbackValue } from "./logic/feedback";

type FeedbackClient = ReturnType<typeof useClient>;

/** Thumbs feedback for one session: loads on mount and updates optimistically, rolling back when the request fails. */
export function createSessionFeedback(sessionId: Accessor<string>, client: FeedbackClient = useClient()) {
  const [state, setState] = createSignal<FeedbackState>({});
  const [error, setError] = createSignal<string | null>(null);
  const load = async (id: string) => {
    try {
      const list = await client.message.feedback.list(id);
      if (id !== sessionId()) return;
      const next: Record<string, FeedbackValue> = {};
      for (const f of list.data ?? []) if (f.value === "good" || f.value === "bad") next[f.message_id] = f.value;
      setState(next);
    } catch {
      // Keep what is shown; thumbs start unpressed.
    }
  };
  createEffect(
    on(sessionId, (id) => {
      setState({});
      void load(id);
    }),
  );
  const change = async (messageId: string, value: FeedbackValue | null) => {
    const id = sessionId();
    const before = state()[messageId] ?? null;
    setState((s) => applyFeedback(s, messageId, value));
    try {
      if (value === null) await client.message.feedback.delete(id, messageId);
      else await client.message.feedback.set(id, messageId, { value });
      setError(null);
    } catch (e) {
      if (id === sessionId()) setState((s) => applyFeedback(s, messageId, before));
      setError(describeError(e));
    }
  };
  return {
    value: (messageId: string): FeedbackValue | null => state()[messageId] ?? null,
    set: (messageId: string, value: FeedbackValue) => change(messageId, value),
    clear: (messageId: string) => change(messageId, null),
    error,
  };
}

export type SessionFeedback = ReturnType<typeof createSessionFeedback>;
