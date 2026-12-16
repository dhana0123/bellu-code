import type { Event } from "@bellucode/client";
import { createStore, reconcile, unwrap } from "solid-js/store";
import {
  applyEvents,
  createFrameBatcher,
  initialJobsState,
  reduceJobs,
  type FrameScheduler,
  type JobsState,
} from "./reducers";

/** Store for background jobs and scan progress (Scanners screen). */
export function createJobsStore(scheduler?: FrameScheduler) {
  const [state, setState] = createStore<JobsState>(initialJobsState());
  const current = (): JobsState => unwrap(state) as JobsState;
  const batcher = createFrameBatcher(
    (events) => setState(reconcile(applyEvents(reduceJobs, current(), events), { merge: true })),
    scheduler,
  );
  return {
    state,
    /** Queues a live event; it is applied within the next animation frame. */
    dispatch: (event: Event) => batcher.push(event),
    flush: batcher.flush,
    /** Marks the held data as refreshed after a refetch. */
    clearStale: () => setState("stale", false),
  };
}

export type JobsStore = ReturnType<typeof createJobsStore>;
