import type { ScanRoot, ScanStreamEvent, ScanStreamMessage } from "@bellucode/client";
import type { RunProgress } from "./engine-logic";

/** Most events kept per Scan_Row. */
export const MAX_EVENTS = 500;

/** What the progress stream has reported for one scan. Extends RunProgress so `engineState` accepts it. */
export interface RunState extends RunProgress {
  /** Newest events, oldest first. */
  events: readonly ScanStreamEvent[];
}

export const emptyRunState = (): RunState => ({ started: [], ended: {}, events: [] });

const END_STATUS = new Set(["ran", "skipped", "failed"]);

/**
 * Folds one stream message into the run state. The percent never decreases, an engine's latest `engine_end` replaces
 * its earlier status, and only the newest 500 events are kept. `done` does not change the state.
 */
export function applyRunMessage(run: RunState | undefined, message: ScanStreamMessage): RunState {
  const base = run ?? emptyRunState();
  if (message.kind === "done") return base;
  if (message.kind === "progress") {
    if (!Number.isFinite(message.percent)) return base;
    const percent = Math.min(100, Math.max(0, message.percent));
    return { ...base, percent: Math.max(base.percent ?? 0, percent) };
  }
  const event = message.event;
  const events = [...base.events, event].slice(-MAX_EVENTS);
  const engine = event.engine;
  if (!engine) return { ...base, events };
  if (event.kind === "engine_start") {
    const started = base.started.includes(engine) ? base.started : [...base.started, engine];
    return { ...base, started, events };
  }
  if (event.kind === "engine_end" && event.status !== undefined && END_STATUS.has(event.status)) {
    const started = base.started.includes(engine) ? base.started : [...base.started, engine];
    return {
      ...base,
      started,
      ended: { ...base.ended, [engine]: event.status as "ran" | "skipped" | "failed" },
      events,
    };
  }
  return { ...base, events };
}

/** True when some root is queued or running but has no scan id, so no stream can show it and the list must be polled. */
export const needsListPoll = (items: readonly ScanRoot[]): boolean =>
  items.some((item) => (item.status === "queued" || item.status === "running") && !item.scanId);
