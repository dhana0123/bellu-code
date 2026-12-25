import type { Event, Message, Part, PermissionRequest, SessionInfo } from "@bellucode/client";
import { applyPartDelta, applyServerText, partText, STREAMED_TYPES, withText } from "../session/logic/deltas";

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
  /**
   * Joined text deltas by part id, for parts that stream (see session/logic/deltas.ts).
   * Absent when no part streams.
   */
  streams?: Record<string, string>;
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

/** The state with `streams` replaced; the key is dropped when no part streams. */
export function withStreams(state: SessionsState, streams: Record<string, string>): SessionsState {
  const rest = { ...state };
  delete rest.streams;
  return Object.keys(streams).length > 0 ? { ...rest, streams } : rest;
}

/** Sets or clears the joined deltas of one part. */
function setStream(streams: Record<string, string> | undefined, partId: string, value: string | undefined): Record<string, string> {
  const next = omit(streams ?? {}, (k) => k === partId);
  if (value !== undefined) next[partId] = value;
  return next;
}

/** Drops the joined deltas of every part of the given messages. */
function dropStreams(state: SessionsState, messageIds: ReadonlySet<string>): SessionsState {
  if (!state.streams) return state;
  const parts = new Set<string>();
  for (const id of messageIds) for (const p of state.parts[id] ?? []) parts.add(p.id);
  return withStreams(state, omit(state.streams, (k) => parts.has(k)));
}

/** Applies a text or reasoning delta to the open part it names. Unknown parts wait for message.part.updated. */
function applyDelta(state: SessionsState, messageId: string, partId: string, delta: string): SessionsState {
  const list = state.parts[messageId];
  const next = applyPartDelta(list, state.streams?.[partId], partId, delta);
  if (!next) return state;
  const parts = next.parts === list ? state.parts : { ...state.parts, [messageId]: [...next.parts] };
  return withStreams({ ...state, parts }, setStream(state.streams, partId, next.streamed));
}
/**
 * Merges a server copy of a part with the deltas already shown for it. Untracked parts are
 * returned unchanged, so the server text wins.
 */
export function mergeStreamed(part: Part, streams: Record<string, string> | undefined): { part: Part; streamed?: string } {
  const streamed = streams?.[part.id];
  if (streamed === undefined || !STREAMED_TYPES.has(part.type)) return { part };
  const next = applyServerText(partText(part), streamed);
  return { part: withText(part, next.text), ...(next.streamed !== undefined ? { streamed: next.streamed } : {}) };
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
        ...dropStreams(state, gone),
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
      // A completed message streams no more; its parts keep their last text.
      const base = message.time_completed ? dropStreams(state, new Set([message.id])) : state;
      return {
        ...base,
        messages: {
          ...state.messages,
          [message.session_id]: upsertSorted(state.messages[message.session_id], message, (m) => m.seq),
        },
      };
    }
    case "message.removed": {
      const { session_id, message_id } = event.data;
      const list = state.messages[session_id];
      if (!list) return state;
      return {
        ...dropStreams(state, new Set([message_id])),
        messages: { ...state.messages, [session_id]: list.filter((m) => m.id !== message_id) },
        parts: omit(state.parts, (k) => k === message_id),
      };
    }
    case "message.part.updated": {
      // The server copy is the source of truth; deltas it does not hold yet stay shown.
      const { part, streamed } = mergeStreamed(event.data.part, state.streams);
      const next = {
        ...state,
        parts: { ...state.parts, [part.message_id]: upsertSorted(state.parts[part.message_id], part, (p) => p.ordinal) },
      };
      return state.streams?.[part.id] === streamed ? next : withStreams(next, setStream(state.streams, part.id, streamed));
    }
    case "text.delta":
    case "reasoning.delta":
      return applyDelta(state, event.data.message_id, event.data.part_id, event.data.delta);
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

/** A `text.delta` or `reasoning.delta` event. */
export type DeltaEvent = Extract<Event, { type: "text.delta" | "reasoning.delta" }>;

/** True when the batch is non-empty and holds only text and reasoning deltas. */
export function deltaOnly(events: readonly Event[]): events is DeltaEvent[] {
  return events.length > 0 && events.every((e) => e.type === "text.delta" || e.type === "reasoning.delta");
}

/**
 * The final result for one part after a delta-only batch. A store writes `text` at
 * `parts[messageId][partIndex].data.text` and sets `streams[partId]` to `streamed`
 * (deleting the key when `streamed` is undefined, as the reducer does).
 * `part` is the whole updated part for stores that replace it instead.
 */
export interface DeltaWrite {
  messageId: string;
  partIndex: number;
  partId: string;
  text: string;
  part: Part;
  streamed?: string;
}

/**
 * Plans the writes a delta-only batch makes, one per touched part, in order of first touch.
 * Applying them equals `applyEvents(reduceSessions, state, events)`. Deltas for unknown parts
 * produce no write. The state is not modified.
 */
export function planDeltas(state: SessionsState, events: readonly DeltaEvent[]): DeltaWrite[] {
  const lists = new Map<string, readonly Part[]>();
  const streams = new Map<string, string | undefined>();
  const touched = new Map<string, string>(); // partId -> messageId, in first-touch order
  for (const event of events) {
    const { message_id: messageId, part_id: partId, delta } = event.data;
    const list = lists.get(messageId) ?? state.parts[messageId];
    const streamed = streams.has(partId) ? streams.get(partId) : state.streams?.[partId];
    const next = applyPartDelta(list, streamed, partId, delta);
    if (!next) continue;
    lists.set(messageId, next.parts);
    streams.set(partId, next.streamed);
    if (!touched.has(partId)) touched.set(partId, messageId);
  }
  const writes: DeltaWrite[] = [];
  for (const [partId, messageId] of touched) {
    const list = lists.get(messageId)!;
    const partIndex = list.findIndex((p) => p.id === partId);
    const part = list[partIndex]!;
    const streamed = streams.get(partId);
    writes.push({ messageId, partIndex, partId, text: partText(part), part, ...(streamed !== undefined ? { streamed } : {}) });
  }
  return writes;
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
