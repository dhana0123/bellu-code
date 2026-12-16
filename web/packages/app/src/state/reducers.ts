import type { Event, Message, Part, PermissionRequest, SessionInfo } from "@bellucode/client";

/** Pure state shapes and reducers. Stores apply them; nothing here touches Solid or the network. */

export interface SessionsState {
  /** Sessions by id. */
  sessions: Record<string, SessionInfo>;
  /** Messages by session id, ordered by `seq`. */
  messages: Record<string, Message[]>;
  /** Parts by message id, ordered by `ordinal`. */
  parts: Record<string, Part[]>;
  /** Pending permission requests by id. */
  permissions: Record<string, PermissionRequest>;
  /** Last session.error payload error by session id. */
  errors: Record<string, unknown>;
  /** Set by server.resync: the held data may be stale and must be refetched. */
  stale: boolean;
}

export interface JobState {
  id: string;
  kind?: string;
  status: string;
}

export interface JobsState {
  jobs: Record<string, JobState>;
  /** Scan output lines by scan root, oldest first, capped at SCAN_LINE_CAP. */
  scanLines: Record<string, string[]>;
  stale: boolean;
}

export const SCAN_LINE_CAP = 200;

export const initialSessionsState = (): SessionsState => ({
  sessions: {},
  messages: {},
  parts: {},
  permissions: {},
  errors: {},
  stale: false,
});

export const initialJobsState = (): JobsState => ({ jobs: {}, scanLines: {}, stale: false });

/** Inserts or replaces the item with the same id, keeping the list sorted by `order`. */
function upsertSorted<T extends { id: string }>(list: readonly T[] | undefined, item: T, order: (t: T) => number): T[] {
  const next = (list ?? []).filter((x) => x.id !== item.id);
  next.push(item);
  return next.sort((a, b) => order(a) - order(b));
}

function omit<T>(record: Record<string, T>, drop: (key: string, value: T) => boolean): Record<string, T> {
  const out: Record<string, T> = {};
  for (const [key, value] of Object.entries(record)) if (!drop(key, value)) out[key] = value;
  return out;
}

/** Applies one event to the session, message, part and permission state. */
export function reduceSessions(state: SessionsState, event: Event): SessionsState {
  switch (event.type) {
    case "session.created":
    case "session.updated": {
      const info = event.data.session;
      // The event omits `busy`; keep what is known.
      const busy = state.sessions[info.id]?.busy ?? false;
      return { ...state, sessions: { ...state.sessions, [info.id]: { ...info, busy } } };
    }
    case "session.deleted": {
      const id = event.data.session_id;
      const gone = new Set((state.messages[id] ?? []).map((m) => m.id));
      return {
        ...state,
        sessions: omit(state.sessions, (k) => k === id),
        messages: omit(state.messages, (k) => k === id),
        parts: omit(state.parts, (k) => gone.has(k)),
        permissions: omit(state.permissions, (_, p) => p.session_id === id),
        errors: omit(state.errors, (k) => k === id),
      };
    }
    case "session.idle": {
      const current = state.sessions[event.data.session_id];
      if (!current) return state;
      return { ...state, sessions: { ...state.sessions, [current.id]: { ...current, busy: false } } };
    }
    case "session.error": {
      const id = event.data.session_id;
      const current = state.sessions[id];
      return {
        ...state,
        sessions: current ? { ...state.sessions, [id]: { ...current, busy: false } } : state.sessions,
        errors: { ...state.errors, [id]: event.data.error },
      };
    }
    case "message.updated": {
      const message = event.data.message;
      return {
        ...state,
        messages: {
          ...state.messages,
          [message.session_id]: upsertSorted(state.messages[message.session_id], message, (m) => m.seq),
        },
      };
    }
    case "message.part.updated": {
      const part = event.data.part;
      return {
        ...state,
        parts: { ...state.parts, [part.message_id]: upsertSorted(state.parts[part.message_id], part, (p) => p.ordinal) },
      };
    }
    case "permission.requested":
      return { ...state, permissions: { ...state.permissions, [event.data.id]: event.data } };
    case "permission.replied":
      return { ...state, permissions: omit(state.permissions, (k) => k === event.data.id) };
    case "server.resync":
      return { ...state, stale: true };
    default:
      return state;
  }
}

/** Applies one event to the job and scan-progress state. */
export function reduceJobs(state: JobsState, event: Event): JobsState {
  switch (event.type) {
    case "job.updated": {
      const { id, kind, status } = event.data;
      const prev = state.jobs[id];
      const job: JobState = { id, status, ...(kind ?? prev?.kind ? { kind: kind ?? prev?.kind } : {}) };
      return { ...state, jobs: { ...state.jobs, [id]: job } };
    }
    case "scan.progress": {
      const { root, line } = event.data;
      const lines = [...(state.scanLines[root] ?? []), line].slice(-SCAN_LINE_CAP);
      return { ...state, scanLines: { ...state.scanLines, [root]: lines } };
    }
    case "server.resync":
      return { ...state, stale: true };
    default:
      return state;
  }
}

/** Folds events into a state in order. */
export function applyEvents<S>(reducer: (state: S, event: Event) => S, state: S, events: readonly Event[]): S {
  return events.reduce(reducer, state);
}

export type FrameScheduler = (flush: () => void) => void;

const defaultScheduler: FrameScheduler = (flush) => {
  if (typeof requestAnimationFrame === "function") requestAnimationFrame(() => flush());
  else setTimeout(flush, 16);
};

/**
 * Queues events and hands the whole batch to `apply` once per animation frame,
 * in arrival order, so a burst of events costs one store update.
 */
export function createFrameBatcher(apply: (events: Event[]) => void, schedule: FrameScheduler = defaultScheduler) {
  let queue: Event[] = [];
  let scheduled = false;
  const flush = () => {
    scheduled = false;
    if (queue.length === 0) return;
    const batch = queue;
    queue = [];
    apply(batch);
  };
  return {
    push(event: Event) {
      queue.push(event);
      if (!scheduled) {
        scheduled = true;
        schedule(flush);
      }
    },
    /** Applies anything queued right away. */
    flush,
  };
}
