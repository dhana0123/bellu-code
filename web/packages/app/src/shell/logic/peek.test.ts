import { describe, expect, it } from "vitest";
import { initialPeek, peek, PEEK_MS, peekVisible, type Peek, type PeekEvent } from "./peek";

const run = (events: PeekEvent[], from: Peek = initialPeek): Peek => events.reduce((s, e) => peek(s, e).state, from);

const peeking = (): Peek => {
  const d = run([{ type: "pointer", edge: true, inside: false }]);
  return run([{ type: "dwell-elapsed", attempt: d.attempt, ready: true }], d);
};

describe("PEEK_MS", () => {
  it("holds the observed timings", () => {
    expect(PEEK_MS).toMatchObject({ edge: 40, toggle: 500, grace: 100, leave: 800, handoff: 1000 });
  });
});

describe("peek", () => {
  it("dwells 40ms at the edge, then peeks and starts the watch", () => {
    const a = peek(initialPeek, { type: "pointer", edge: true, inside: false });
    expect(a.state.status).toBe("dwelling");
    expect(a.effects).toEqual([{ type: "start-timer", kind: "dwell", attempt: a.state.attempt, ms: 40 }]);
    const b = peek(a.state, { type: "dwell-elapsed", attempt: a.state.attempt, ready: true });
    expect(b.state.status).toBe("peeking");
    expect(b.effects).toContainEqual({ type: "start-watch", ms: 150 });
  });

  it("dwells 500ms on the toggle only when allowed", () => {
    expect(peek(initialPeek, { type: "toggle-enter", canPeek: false }).state).toBe(initialPeek);
    const a = peek(initialPeek, { type: "toggle-enter", canPeek: true });
    expect(a.effects[0]).toMatchObject({ kind: "dwell", ms: 500 });
    expect(peek(a.state, { type: "toggle-leave" }).state.status).toBe("idle");
  });

  it("cancels a pending dwell on interrupt or leaving the edge", () => {
    const d = run([{ type: "pointer", edge: true, inside: false }]);
    expect(run([{ type: "interrupt" }], d).status).toBe("idle");
    expect(run([{ type: "pointer", edge: false, inside: false }], d).status).toBe("idle");
  });

  it("goes through grace to leaving, then idle on slide end", () => {
    const g = peek(peeking(), { type: "pointer", edge: false, inside: false });
    expect(g.state.status).toBe("grace");
    expect(g.effects[0]).toMatchObject({ kind: "grace", ms: 100 });
    const l = peek(g.state, { type: "grace-elapsed", attempt: g.state.attempt, inside: false });
    expect(l.state.status).toBe("leaving");
    expect(l.effects).toContainEqual({ type: "start-timer", kind: "leave", attempt: l.state.attempt, ms: 800 });
    expect(peek(l.state, { type: "slide-ended", attempt: l.state.attempt }).state.status).toBe("idle");
  });

  it("returns to peeking when the pointer comes back during grace", () => {
    const g = run([{ type: "pointer", edge: false, inside: false }], peeking());
    expect(run([{ type: "pointer", edge: false, inside: true }], g).status).toBe("peeking");
    const back = peek(g, { type: "grace-elapsed", attempt: g.attempt, inside: true });
    expect(back.state.status).toBe("peeking");
  });

  it("turns around while leaving when the pointer is at the edge", () => {
    const l = run([{ type: "escape" }], peeking());
    expect(l.status).toBe("leaving");
    expect(run([{ type: "pointer", edge: true, inside: false }], l).status).toBe("peeking");
  });

  it.each(["escape", "blur", "focus-left"] as const)("%s slides out of a shown peek", (type) => {
    const s = run([{ type }], peeking());
    expect(s.status).toBe("leaving");
    expect(peekVisible(s)).toBe(true);
  });

  it("ignores stale attempt numbers", () => {
    const d = run([{ type: "pointer", edge: true, inside: false }]);
    const stale = peek(d, { type: "dwell-elapsed", attempt: d.attempt - 1, ready: true });
    expect(stale.state).toBe(d);
    expect(stale.effects).toEqual([]);
    const l = run([{ type: "escape" }], peeking());
    expect(peek(l, { type: "slide-ended", attempt: l.attempt - 1 }).state).toBe(l);
    const g = run([{ type: "pointer", edge: false, inside: false }], peeking());
    expect(peek(g, { type: "grace-elapsed", attempt: g.attempt + 5, inside: false }).state).toBe(g);
  });

  it("returns to idle when the dwell ends not ready", () => {
    const d = run([{ type: "pointer", edge: true, inside: false }]);
    expect(run([{ type: "dwell-elapsed", attempt: d.attempt, ready: false }], d).status).toBe("idle");
  });

  it("hands over to the dock from a peek, then idles on handoff end or timeout", () => {
    const h = peek(peeking(), { type: "dock-opened" });
    expect(h.state.status).toBe("handing-off");
    expect(h.effects).toContainEqual({ type: "start-timer", kind: "handoff", attempt: h.state.attempt, ms: 1000 });
    expect(peek(h.state, { type: "handoff-ended", attempt: h.state.attempt }).state.status).toBe("idle");
  });

  it("stays off while docked and returns to idle when the dock closes", () => {
    const off = run([{ type: "dock-opened" }]);
    expect(off.status).toBe("off");
    const events: PeekEvent[] = [
      { type: "pointer", edge: true, inside: true },
      { type: "toggle-enter", canPeek: true },
      { type: "escape" },
    ];
    expect(run(events, off)).toBe(off);
    expect(run([{ type: "dock-closed" }], off).status).toBe("idle");
  });

  it("goes off and clears timers on disable", () => {
    const r = peek(peeking(), { type: "disable" });
    expect(r.state.status).toBe("off");
    expect(r.effects).toContainEqual({ type: "clear-timer" });
  });

  it("never lowers the attempt number", () => {
    let s = initialPeek;
    const events: PeekEvent[] = [
      { type: "pointer", edge: true, inside: false },
      { type: "interrupt" },
      { type: "toggle-enter", canPeek: true },
      { type: "toggle-leave" },
      { type: "dock-opened" },
      { type: "dock-closed" },
    ];
    for (const e of events) {
      const n = peek(s, e).state;
      expect(n.attempt).toBeGreaterThanOrEqual(s.attempt);
      s = n;
    }
  });
});
