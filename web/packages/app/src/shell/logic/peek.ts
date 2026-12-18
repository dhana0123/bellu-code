/**
 * Peek reducer: state machine for the collapsed sidebar sliding in over the
 * main area. Pure. The shell runs the timers and the pointer watch named in
 * the returned effects and feeds results back with the attempt number they
 * were started with. A result with another attempt is ignored.
 */

export type PeekStatus = "idle" | "dwelling" | "peeking" | "grace" | "leaving" | "handing-off" | "off";

export interface Peek {
  status: PeekStatus;
  attempt: number;
  from?: "edge" | "toggle";
}

export const PEEK_MS = { edge: 40, toggle: 500, grace: 100, watch: 150, leave: 800, handoff: 1000 } as const;

export type PeekTimerKind = "dwell" | "grace" | "leave" | "handoff";

export type PeekEvent =
  /** `inside` is the peek panel, the toggle and the corridor between them. */
  | { type: "pointer"; edge: boolean; inside: boolean }
  | { type: "toggle-enter"; canPeek: boolean }
  | { type: "toggle-leave" }
  | { type: "dwell-elapsed"; attempt: number; ready: boolean }
  | { type: "grace-elapsed"; attempt: number; inside: boolean }
  | { type: "slide-ended"; attempt: number }
  | { type: "handoff-ended"; attempt: number }
  | { type: "interrupt" }
  | { type: "escape" }
  | { type: "blur" }
  | { type: "focus-left" }
  | { type: "dock-opened" }
  | { type: "dock-closed" }
  | { type: "disable" };

export type PeekEffect =
  | { type: "start-timer"; kind: PeekTimerKind; attempt: number; ms: number }
  | { type: "clear-timer" }
  | { type: "start-watch"; ms: number }
  | { type: "stop-watch" };

export interface PeekResult {
  state: Peek;
  effects: PeekEffect[];
}

export const initialPeek: Peek = { status: "idle", attempt: 0 };

/** True while the peek panel is rendered (data-peek open or closing). */
export const peekVisible = (s: Peek): boolean => s.status === "peeking" || s.status === "grace" || s.status === "leaving";

const same = (s: Peek): PeekResult => ({ state: s, effects: [] });

const CLEAR: PeekEffect[] = [{ type: "clear-timer" }, { type: "stop-watch" }];

function to(s: Peek, status: PeekStatus, effects: PeekEffect[], bump: boolean, from?: Peek["from"]): PeekResult {
  const state: Peek = { status, attempt: bump ? s.attempt + 1 : s.attempt };
  if (from) state.from = from;
  return { state, effects };
}

function timer(kind: PeekTimerKind, attempt: number, ms: number): PeekEffect {
  return { type: "start-timer", kind, attempt, ms };
}

function idle(s: Peek): PeekResult {
  return s.status === "idle" ? same(s) : to(s, "idle", CLEAR, true);
}

function leave(s: Peek): PeekResult {
  const attempt = s.attempt + 1;
  return {
    state: { status: "leaving", attempt },
    effects: [{ type: "clear-timer" }, { type: "stop-watch" }, timer("leave", attempt, PEEK_MS.leave)],
  };
}

export function peek(s: Peek, e: PeekEvent): PeekResult {
  if (s.status === "off" && e.type !== "dock-closed") return same(s);

  switch (e.type) {
    case "dock-opened": {
      if (s.status === "handing-off") return same(s);
      if (s.status === "peeking" || s.status === "grace") {
        const attempt = s.attempt + 1;
        return {
          state: { status: "handing-off", attempt },
          effects: [{ type: "clear-timer" }, { type: "stop-watch" }, timer("handoff", attempt, PEEK_MS.handoff)],
        };
      }
      return to(s, "off", CLEAR, true);
    }
    case "dock-closed":
      return s.status === "idle" ? same(s) : to(s, "idle", CLEAR, true);
    case "disable":
      return to(s, "off", CLEAR, true);

    case "escape":
    case "blur":
    case "focus-left":
      if (s.status === "peeking" || s.status === "grace") return leave(s);
      if (s.status === "dwelling") return idle(s);
      return same(s);

    case "interrupt":
      return s.status === "dwelling" ? idle(s) : same(s);

    case "pointer": {
      if (s.status === "idle" && e.edge) {
        const attempt = s.attempt + 1;
        return {
          state: { status: "dwelling", attempt, from: "edge" },
          effects: [timer("dwell", attempt, PEEK_MS.edge)],
        };
      }
      if (s.status === "dwelling" && s.from === "edge" && !e.edge) return idle(s);
      if (s.status === "peeking" && !e.inside) {
        const attempt = s.attempt + 1;
        return { state: { status: "grace", attempt }, effects: [timer("grace", attempt, PEEK_MS.grace)] };
      }
      if (s.status === "grace" && e.inside) {
        return to(s, "peeking", [{ type: "clear-timer" }], true);
      }
      if (s.status === "leaving" && e.edge) {
        return to(s, "peeking", [{ type: "clear-timer" }, { type: "start-watch", ms: PEEK_MS.watch }], true);
      }
      return same(s);
    }

    case "toggle-enter": {
      if (s.status !== "idle" || !e.canPeek) return same(s);
      const attempt = s.attempt + 1;
      return {
        state: { status: "dwelling", attempt, from: "toggle" },
        effects: [timer("dwell", attempt, PEEK_MS.toggle)],
      };
    }
    case "toggle-leave":
      return s.status === "dwelling" && s.from === "toggle" ? idle(s) : same(s);

    case "dwell-elapsed": {
      if (e.attempt !== s.attempt || s.status !== "dwelling") return same(s);
      if (!e.ready) return idle(s);
      return to(s, "peeking", [{ type: "clear-timer" }, { type: "start-watch", ms: PEEK_MS.watch }], false);
    }
    case "grace-elapsed": {
      if (e.attempt !== s.attempt || s.status !== "grace") return same(s);
      return e.inside ? to(s, "peeking", [], true) : leave(s);
    }
    case "slide-ended":
    case "handoff-ended": {
      if (e.attempt !== s.attempt) return same(s);
      if (e.type === "slide-ended" && s.status !== "leaving") return same(s);
      if (e.type === "handoff-ended" && s.status !== "handing-off") return same(s);
      return to(s, "idle", CLEAR, true);
    }
  }
}
