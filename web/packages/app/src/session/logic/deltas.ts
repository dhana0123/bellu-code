import type { Event, Message, Part } from "@bellucode/client";

/*
 * Streaming rule for text and reasoning parts.
 *
 * The server commits a part on its first append, so `message.part.updated` for a new part
 * arrives before the part's first delta, and that first commit already holds the first delta.
 * Later commits come at most every 50 ms with the full text, and a commit can include text
 * whose delta event has not arrived yet. Order alone cannot tell whether a delta is already in
 * the committed text.
 *
 * The client therefore keeps, per part, `streamed`: every delta of the part joined in order,
 * starting from the part's first delta. Both `streamed` and the server text are prefixes of the
 * same final text, so the part shows whichever is longer. A delta is never added to the server
 * text directly, which is what keeps a delta that is already in a commit from showing twice.
 *
 * - Tracking starts when a delta arrives for a part whose text equals that delta (the first
 *   commit). A part seen mid-stream (for example after a reload) is not tracked; it follows
 *   `message.part.updated` alone.
 * - When neither text is a prefix of the other, deltas were missed: tracking stops and the
 *   server text wins. `message.part.updated` stays the source of truth.
 */

export interface StreamedText {
  /** The text to show. */
  text: string;
  /** Joined deltas of the part since its first delta; undefined when the part is not tracked. */
  streamed?: string;
}

/** Returns the longer of two texts when one is a prefix of the other, else null. */
function longerPrefix(a: string, b: string): string | null {
  if (a.startsWith(b)) return a;
  if (b.startsWith(a)) return b;
  return null;
}

/** Applies one `text.delta` or `reasoning.delta` to a part showing `text`. */
export function applyTextDelta(text: string, streamed: string | undefined, delta: string): StreamedText {
  if (delta === "") return streamed === undefined ? { text } : { text, streamed };
  if (streamed === undefined) return text === delta ? { text, streamed: delta } : { text };
  const next = streamed + delta;
  const shown = longerPrefix(next, text);
  return shown === null ? { text } : { text: shown, streamed: next };
}

/** Applies the full text of a `message.part.updated` (or a fetched part) to a tracked part. */
export function applyServerText(server: string, streamed: string | undefined): StreamedText {
  if (streamed === undefined) return { text: server };
  const shown = longerPrefix(streamed, server);
  return shown === null ? { text: server } : { text: shown, streamed };
}

/** The `text` field of a part's data, or "". */
export function partText(part: Part): string {
  const text = (part.data as { text?: unknown } | null)?.text;
  return typeof text === "string" ? text : "";
}

/** Part types that receive text deltas. */
export const STREAMED_TYPES = new Set(["text", "reasoning"]);

/** The part with its text replaced; the same object when the text is unchanged. */
export function withText(part: Part, text: string): Part {
  if (partText(part) === text) return part;
  const data = part.data && typeof part.data === "object" ? (part.data as Record<string, unknown>) : {};
  return { ...part, data: { ...data, text } };
}

/**
 * Applies a `text.delta` or `reasoning.delta` to the part with id `partId` in a message's part list (Req 7.3, 7.4).
 * Returns null when no streamed part has that id: the delta is dropped, and the part's next
 * `message.part.updated` brings its stored text. `streamed` is the part's joined deltas so far.
 */
export function applyPartDelta(
  parts: readonly Part[] | undefined,
  streamed: string | undefined,
  partId: string,
  delta: string,
): { parts: readonly Part[]; streamed?: string } | null {
  const part = parts?.find((p) => p.id === partId);
  if (!parts || !part || !STREAMED_TYPES.has(part.type)) return null;
  const next = applyTextDelta(partText(part), streamed, delta);
  const updated = withText(part, next.text);
  const list = updated === part ? parts : parts.map((p) => (p.id === partId ? updated : p));
  return next.streamed !== undefined ? { parts: list, streamed: next.streamed } : { parts: list };
}
/*
 * Per-session transient state of the session screen: tool calls whose input is still
 * streaming, the pending retry and the compaction status. None of it is stored by the server
 * in a form the message list returns, so it lives beside the persistent reducer.
 */

/** A tool call between `tool.input.started` and its tool part (or `tool.input.ended`). */
export interface PreparingTool {
  partId: string;
  messageId: string;
  callId: string;
  tool: string;
  /** Raw argument text streamed so far. */
  input: string;
}

export interface RetryNote {
  attempt: number;
  delayMs: number;
  /** Unix milliseconds of the next attempt. */
  at: number;
  error: string;
}

export interface CompactionNote {
  status: "started" | "ended" | "failed";
  reason: string;
  error: string;
}

export interface LiveState {
  preparing: PreparingTool[];
  retry: RetryNote | null;
  compaction: CompactionNote | null;
  /** Live shell output per tool part id, capped to the last SHELL_OUTPUT_CAP bytes. */
  shellOutput: Record<string, string>;
  /** Status of background shells by shell id ("running", "exited", "killed"), from shell.* events. */
  shells?: Record<string, string>;
}

export const initialLiveState = (): LiveState => ({ preparing: [], retry: null, compaction: null, shellOutput: {} });

/** Maximum bytes of live shell output kept per part. */
export const SHELL_OUTPUT_CAP = 65536;

/** Keeps the last `cap` bytes of `text` (UTF-8), starting on a character boundary. */
export function capTail(text: string, cap: number = SHELL_OUTPUT_CAP): string {
  if (text.length * 3 <= cap) return text;
  const bytes = new TextEncoder().encode(text);
  if (bytes.length <= cap) return text;
  let start = bytes.length - cap;
  while (start < bytes.length && (bytes[start]! & 0xc0) === 0x80) start++;
  return new TextDecoder().decode(bytes.subarray(start));
}

/** Status of a background shell from shell.* events, or undefined when no event was seen. */
export function shellStatusFor(state: LiveState | undefined, shellId: string): string | undefined {
  return state?.shells?.[shellId];
}
/** Live shell output of a tool part, or "". */
export function shellOutputFor(state: LiveState, partId: string): string {
  return state.shellOutput[partId] ?? "";
}

function dropShell(state: LiveState, partId: string): LiveState {
  if (!(partId in state.shellOutput)) return state;
  const rest = { ...state.shellOutput };
  delete rest[partId];
  return { ...state, shellOutput: rest };
}

/** A readable message from an error payload (a string or an object with `message`). */
export function errorText(error: unknown): string {
  if (typeof error === "string") return error;
  const message = (error as { message?: unknown } | null)?.message;
  return typeof message === "string" ? message : "";
}

function sessionOf(event: Event): string | undefined {
  const data = event.data as { session_id?: unknown; part?: { session_id?: unknown } } | null;
  if (typeof data?.session_id === "string") return data.session_id;
  return typeof data?.part?.session_id === "string" ? data.part.session_id : undefined;
}

/**
 * Applies one event to the transient state of `sessionId`. Events of other sessions and
 * unrelated types return the same state object.
 */
export function applyLiveEvent(state: LiveState, sessionId: string, event: Event): LiveState {
  if (event.type === "server.resync") {
    const empty = Object.keys(state.shellOutput).length === 0;
    return state.preparing.length === 0 && !state.retry && empty ? state : { ...state, preparing: [], retry: null, shellOutput: {} };
  }
  if (sessionOf(event) !== sessionId) return state;
  switch (event.type) {
    case "tool.input.started": {
      const { part_id, message_id, call_id, tool } = event.data;
      const rest = state.preparing.filter((p) => p.partId !== part_id);
      return { ...state, preparing: [...rest, { partId: part_id, messageId: message_id, callId: call_id, tool, input: "" }] };
    }
    case "tool.input.delta": {
      const { part_id, delta } = event.data;
      if (!state.preparing.some((p) => p.partId === part_id)) return state;
      return { ...state, preparing: state.preparing.map((p) => (p.partId === part_id ? { ...p, input: p.input + delta } : p)) };
    }
    case "tool.output.delta": {
      const { part_id, delta } = event.data;
      if (delta === "") return state;
      return { ...state, shellOutput: { ...state.shellOutput, [part_id]: capTail((state.shellOutput[part_id] ?? "") + delta) } };
    }
    case "shell.started":
    case "shell.updated":
    case "shell.exited": {
      const { id, status } = event.data;
      if (state.shells?.[id] === status) return state;
      return { ...state, shells: { ...state.shells, [id]: status } };
    }
    case "tool.input.ended":
      return dropShell(dropPreparing(state, event.data.part_id), event.data.part_id);
    case "message.part.updated":
      // The real tool part replaces the preparing row and the live output.
      return dropShell(dropPreparing(state, event.data.part.id), event.data.part.id);
    case "session.retry": {
      const { attempt, delay_ms, at, error } = event.data;
      return { ...state, retry: { attempt, delayMs: delay_ms, at, error: errorText(error) } };
    }
    case "step.started":
      // A new step ends the wait; a finished compaction is shown by its part from here on.
      if (!state.retry && state.compaction?.status !== "ended") return state;
      return { ...state, retry: null, compaction: state.compaction?.status === "ended" ? null : state.compaction };
    case "turn.started":
      return state.retry || state.compaction ? { ...state, retry: null, compaction: null } : state;
    case "compaction.started":
    case "compaction.ended":
    case "compaction.failed": {
      const status = event.type === "compaction.started" ? "started" : event.type === "compaction.ended" ? "ended" : "failed";
      return { ...state, compaction: { status, reason: event.data.reason, error: errorText(event.data.error) } };
    }
    case "session.idle":
    case "session.error": {
      // The turn is over: nothing is preparing or waiting, and a running compaction is stale.
      const compaction = state.compaction?.status === "started" ? null : state.compaction;
      if (state.preparing.length === 0 && !state.retry && compaction === state.compaction) return state;
      return { ...state, preparing: [], retry: null, compaction };
    }
    default:
      return state;
  }
}

function dropPreparing(state: LiveState, partId: string): LiveState {
  return state.preparing.some((p) => p.partId === partId)
    ? { ...state, preparing: state.preparing.filter((p) => p.partId !== partId) }
    : state;
}

/** Preparing rows of one message whose tool part has not arrived yet. */
export function preparingFor(preparing: readonly PreparingTool[], messageId: string, parts: readonly Part[] | undefined): PreparingTool[] {
  const known = new Set((parts ?? []).map((p) => p.id));
  return preparing.filter((p) => p.messageId === messageId && !known.has(p.partId));
}

/** "Retrying in Ns (attempt k)…", counting down to the scheduled time. */
export function retryText(note: RetryNote, now: number): string {
  const seconds = Math.max(0, Math.ceil((note.at - now) / 1000));
  return `Retrying in ${seconds}s (attempt ${note.attempt})…`;
}

/** The status line of a compaction. */
export function compactionText(note: CompactionNote): string {
  switch (note.status) {
    case "started":
      return note.reason === "manual" ? "Compacting the conversation…" : "Context is full, compacting the conversation…";
    case "ended":
      return "Conversation compacted";
    default:
      return note.error ? `Compaction failed: ${note.error}` : "Compaction failed";
  }
}

/** A user message the runtime wrote (continue, split, restart, instruction update). */
export function isSynthetic(message: Message): boolean {
  return message.role === "user" && message.synthetic === true;
}

/** One line for a synthetic message note: its text with whitespace collapsed. */
export function syntheticLine(parts: readonly Part[] | undefined): string {
  const text = (parts ?? [])
    .filter((p) => p.type === "text")
    .map(partText)
    .join(" ")
    .replace(/\s+/g, " ")
    .trim();
  return text || "Added by Bellu";
}
