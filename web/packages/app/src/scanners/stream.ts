import type { ScanStreamMessage, ScansApi } from "@bellucode/client";
import {
  backoffMs,
  initialStreamState,
  POLL_MS,
  selectLastEventId,
  selectPolling,
  transition,
  type StreamEvent,
  type StreamState,
} from "./stream-machine";

export interface ProgressStreamInput {
  api: Pick<ScansApi, "openStream">;
  scanId: string;
  /** Called for every message of the stream, including `done`. */
  onMessage?: (message: ScanStreamMessage) => void;
  /** Re-reads the Scan_Root list. Called after `done`, on each poll and on `job.updated` / `server.resync`. */
  reloadRoots: () => void | Promise<void>;
  /** True while the scan's root is still queued or running. Ends the poll fallback. */
  isBusy: () => boolean;
  /** Subscribes to the global event stream; returns the unsubscribe function. */
  subscribeEvents?: (listener: (event: { type: string }) => void) => () => void;
}

/**
 * Holds the progress stream of one scan: reconnects with backoff, resumes from the last applied event, and falls
 * back to polling the root list after repeated failures. Returns a function that aborts the stream and clears timers.
 */
export function startProgressStream(input: ProgressStreamInput): () => void {
  let state: StreamState = initialStreamState;
  let disposed = false;
  let controller: AbortController | undefined;
  let timer: ReturnType<typeof setTimeout> | undefined;

  const clearTimer = () => {
    if (timer !== undefined) clearTimeout(timer);
    timer = undefined;
  };
  const dispatch = (event: StreamEvent) => {
    state = transition(state, event);
  };
  const reload = async () => {
    try {
      await input.reloadRoots();
    } catch {
      // The next event or poll reloads again.
    }
  };

  const schedulePoll = () => {
    clearTimer();
    timer = setTimeout(() => {
      timer = undefined;
      void poll();
    }, POLL_MS);
  };
  const poll = async () => {
    await reload();
    if (disposed || !selectPolling(state)) return;
    if (input.isBusy()) {
      schedulePoll();
    } else {
      dispatch({ type: "idle" });
    }
  };

  const fail = () => {
    dispatch({ type: "error" });
    if (state.phase === "backoff") {
      clearTimer();
      timer = setTimeout(() => {
        timer = undefined;
        dispatch({ type: "retryDue" });
        void connect();
      }, backoffMs(state.attempt));
    } else if (selectPolling(state)) {
      schedulePoll();
    }
  };

  async function connect(): Promise<void> {
    if (disposed) return;
    if (state.phase === "closed") dispatch({ type: "start" });
    if (!input.api.openStream) {
      // Nothing to stream from; the list poll is all there is.
      state = { ...state, phase: "polling" };
      schedulePoll();
      return;
    }
    const mine = new AbortController();
    controller = mine;
    const lastId = selectLastEventId(state);
    try {
      const messages = input.api.openStream(input.scanId, {
        lastEventId: lastId === undefined ? undefined : String(lastId),
        signal: mine.signal,
      });
      dispatch({ type: "open" });
      for await (const message of messages) {
        if (disposed || mine.signal.aborted) return;
        const id = message.kind === "event" ? Number(message.id) : undefined;
        dispatch({ type: "message", id: id !== undefined && Number.isFinite(id) ? id : undefined });
        input.onMessage?.(message);
        if (message.kind === "done") {
          dispatch({ type: "done" });
          mine.abort();
          await reload();
          return;
        }
      }
    } catch {
      if (disposed || mine.signal.aborted) return;
      fail();
      return;
    }
    // The stream ended without a `done` message.
    if (!disposed && !mine.signal.aborted) fail();
  }

  const unsubscribe = input.subscribeEvents?.((event) => {
    if (event.type === "job.updated" || event.type === "server.resync") void reload();
  });

  void connect();

  return () => {
    if (disposed) return;
    disposed = true;
    dispatch({ type: "dispose" });
    clearTimer();
    controller?.abort();
    unsubscribe?.();
  };
}
