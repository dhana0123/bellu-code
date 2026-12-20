// Pure lifecycle machine for one scan's progress stream. No timers, no DOM:
// the caller owns the abort controller and timers and feeds events in.

export const MAX_FAILURES = 5;
export const POLL_MS = 5000;

export type StreamPhase = "closed" | "connecting" | "open" | "backoff" | "polling";

export type StreamState = {
  readonly phase: StreamPhase;
  /** Consecutive failures since the last message. */
  readonly attempt: number;
  /** `seq` of the last applied event; kept across reconnects. */
  readonly lastEventId?: number;
};

export type StreamEvent =
  | { type: "start" }
  | { type: "open" }
  | { type: "message"; id?: number }
  | { type: "error" }
  | { type: "retryDue" }
  | { type: "done" }
  | { type: "idle" }
  | { type: "dispose" };

export const initialStreamState: StreamState = { phase: "closed", attempt: 0 };

/** Delay before reconnecting after `n` consecutive failures. */
export const backoffMs = (n: number): number => Math.min(30000, 1000 * 2 ** (Math.max(1, n) - 1));

export const transition = (state: StreamState, event: StreamEvent): StreamState => {
  switch (event.type) {
    case "start":
      return state.phase === "closed" ? { ...state, phase: "connecting", attempt: 0 } : state;
    case "open":
      return state.phase === "connecting" ? { ...state, phase: "open" } : state;
    case "message": {
      const lastEventId = event.id ?? state.lastEventId;
      if (state.phase === "connecting" || state.phase === "open") return { phase: "open", attempt: 0, lastEventId };
      return lastEventId === state.lastEventId ? state : { ...state, lastEventId };
    }
    case "error": {
      if (state.phase !== "connecting" && state.phase !== "open") return state;
      const attempt = state.attempt + 1;
      return { ...state, attempt, phase: attempt >= MAX_FAILURES ? "polling" : "backoff" };
    }
    case "retryDue":
      return state.phase === "backoff" ? { ...state, phase: "connecting" } : state;
    case "done":
      return state.phase === "open" || state.phase === "connecting" ? { ...state, phase: "closed", attempt: 0 } : state;
    case "idle":
      return state.phase === "polling" ? { ...state, phase: "closed", attempt: 0 } : state;
    case "dispose":
      return { ...state, phase: "closed", attempt: 0 };
  }
};

export const selectLastEventId = (state: StreamState): number | undefined => state.lastEventId;
export const selectShouldStream = (state: StreamState): boolean => state.phase === "connecting" || state.phase === "open";
export const selectPolling = (state: StreamState): boolean => state.phase === "polling";
