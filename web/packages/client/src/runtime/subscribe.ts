import { EVENT_TYPES } from "../gen/events";
import type { StreamSpec } from "../gen/operations";
import { buildUrl } from "./request";

/** Why one stream message was skipped. */
export interface StreamDecodeError {
  /** SSE event name. */
  eventType: string;
  /** Raw data line. */
  raw: string;
  message: string;
}

/** The subset of the browser EventSource that subscribe() uses. */
export interface EventSourceLike {
  readonly readyState: number;
  onopen: ((ev: Event) => unknown) | null;
  onerror: ((ev: Event) => unknown) | null;
  addEventListener(type: string, listener: (ev: MessageEvent) => unknown): void;
  close(): void;
}
export type EventSourceFactory = (url: string, init: { withCredentials: boolean }) => EventSourceLike;

export interface SubscribeOptions<R> {
  baseUrl: string;
  spec: StreamSpec<R>;
  onEvent: (event: R) => void;
  /** Called for each message that is not valid JSON or fails to decode. The message is skipped and the stream continues. */
  onDecodeError?: (error: StreamDecodeError) => void;
  onOpen?: () => void;
  /** Called on each connection loss. The wrapper reconnects by itself. */
  onError?: (attempt: number) => void;
  /** Resume point for the first connection. */
  lastEventId?: string;
  /** Names of the SSE events to listen for. Defaults to every Event type of the contract. */
  eventTypes?: readonly string[];
  eventSource?: EventSourceFactory;
  /** Delay before reconnecting after the browser gave up. Default 1000 ms, doubling to 15 000 ms. */
  reconnectDelayMs?: number;
}

const CLOSED = 2;
const MAX_DELAY_MS = 15_000;

/**
 * subscribe opens the Event_Stream. Messages that fail to decode are reported
 * through onDecodeError and skipped. When the browser closes the connection
 * for good, a new one is opened with the last seen event id as last_event_id,
 * so the server can replay what was missed. Returns a function that closes the stream.
 */
export function subscribe<R>(opts: SubscribeOptions<R>): () => void {
  const factory: EventSourceFactory =
    opts.eventSource ?? ((url, init) => new EventSource(url, init) as unknown as EventSourceLike);
  const types = opts.eventTypes ?? EVENT_TYPES;
  const baseDelay = opts.reconnectDelayMs ?? 1000;

  let lastId = opts.lastEventId;
  let source: EventSourceLike | undefined;
  let stopped = false;
  let attempt = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;

  const handle = (ev: MessageEvent): void => {
    if (stopped) return;
    const raw = typeof ev.data === "string" ? ev.data : String(ev.data);
    const skip = (message: string): void => opts.onDecodeError?.({ eventType: ev.type, raw, message });

    let data: unknown;
    try {
      data = JSON.parse(raw);
    } catch {
      skip("data is not valid JSON");
      return;
    }
    // Heartbeat and resync messages carry no id; keep the last real one.
    const id = ev.lastEventId !== "" && ev.lastEventId != null ? Number(ev.lastEventId) : undefined;
    const candidate: Record<string, unknown> = { type: ev.type, data };
    if (id !== undefined && Number.isFinite(id)) candidate.id = id;

    const decoded = opts.spec.decode(candidate);
    if (!decoded.ok) {
      const first = decoded.errors[0];
      skip(first ? `${first.path}: ${first.message}` : "event failed to decode");
      return;
    }
    if (ev.lastEventId) lastId = ev.lastEventId;
    try {
      opts.onEvent(decoded.value);
    } catch {
      // A throwing consumer must not stop the stream.
    }
  };

  const connect = (): void => {
    const query = { ...(opts.spec.query ?? {}) };
    if (lastId !== undefined && lastId !== "") query.last_event_id = lastId;
    const url = buildUrl(opts.baseUrl, opts.spec.path, opts.spec.params, query);
    const es = factory(url, { withCredentials: true });
    source = es;
    for (const t of types) es.addEventListener(t, handle);
    es.onopen = () => {
      if (stopped) return;
      attempt = 0;
      opts.onOpen?.();
    };
    es.onerror = () => {
      if (stopped) return;
      attempt += 1;
      opts.onError?.(attempt);
      // While readyState is not CLOSED the browser reconnects itself and sends Last-Event-ID.
      if (es.readyState !== CLOSED) return;
      es.close();
      const delay = Math.min(baseDelay * 2 ** (attempt - 1), MAX_DELAY_MS);
      timer = setTimeout(() => {
        timer = undefined;
        if (!stopped) connect();
      }, delay);
    };
  };

  connect();

  return () => {
    stopped = true;
    if (timer !== undefined) clearTimeout(timer);
    source?.close();
  };
}
