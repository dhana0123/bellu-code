import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { navMotion, navPresent, type NavEvent, type NavMotion, type NavPhase } from "./nav-motion";

const phases: NavPhase[] = ["open", "opening", "closing", "closed"];

describe("navMotion", () => {
  it("toggle from open starts closing with a timeout", () => {
    const r = navMotion({ phase: "open", attempt: 0 }, { type: "toggle", reduced: false });
    expect(r.state).toEqual({ phase: "closing", attempt: 1 });
    expect(r.effects).toEqual([{ type: "start-timeout", attempt: 1, ms: 1500 }]);
  });

  it("toggle from closed starts opening; mid-flight toggle reverses", () => {
    const a = navMotion({ phase: "closed", attempt: 2 }, { type: "toggle", reduced: false }).state;
    expect(a).toEqual({ phase: "opening", attempt: 3 });
    expect(navMotion(a, { type: "toggle", reduced: false }).state).toEqual({ phase: "closing", attempt: 4 });
  });

  it("landed and timed-out settle to the rest phase", () => {
    expect(navMotion({ phase: "opening", attempt: 1 }, { type: "landed", attempt: 1 }).state.phase).toBe("open");
    expect(navMotion({ phase: "closing", attempt: 1 }, { type: "timed-out", attempt: 1 }).state.phase).toBe("closed");
  });

  it("ignores stale attempts and rest phases", () => {
    const s: NavMotion = { phase: "closing", attempt: 3 };
    expect(navMotion(s, { type: "landed", attempt: 2 })).toEqual({ state: s, effects: [] });
    const o: NavMotion = { phase: "open", attempt: 3 };
    expect(navMotion(o, { type: "landed", attempt: 3 })).toEqual({ state: o, effects: [] });
  });

  it("reduced motion goes straight to rest, fading in on open", () => {
    const open = navMotion({ phase: "closed", attempt: 0 }, { type: "toggle", reduced: true });
    expect(open.state).toEqual({ phase: "open", attempt: 1 });
    expect(open.effects).toContainEqual({ type: "fade-in" });
    const close = navMotion({ phase: "open", attempt: 0 }, { type: "toggle", reduced: true });
    expect(close.state.phase).toBe("closed");
  });

  it("set to the current target is a no-op", () => {
    const s: NavMotion = { phase: "opening", attempt: 5 };
    expect(navMotion(s, { type: "set", open: true, reduced: false })).toEqual({ state: s, effects: [] });
  });

  it("navPresent is false only when closed", () => {
    expect(phases.filter((p) => !navPresent(p))).toEqual(["closed"]);
  });

  it("property: attempts never decrease, stale events change nothing, reduced ends at rest", () => {
    const ev: fc.Arbitrary<NavEvent> = fc.oneof(
      fc.record({ type: fc.constant("toggle" as const), reduced: fc.boolean() }),
      fc.record({ type: fc.constant("set" as const), open: fc.boolean(), reduced: fc.boolean() }),
      fc.record({ type: fc.constant("landed" as const), attempt: fc.nat(8) }),
      fc.record({ type: fc.constant("timed-out" as const), attempt: fc.nat(8) }),
    );
    fc.assert(
      fc.property(fc.array(ev, { maxLength: 30 }), (events) => {
        let s: NavMotion = { phase: "open", attempt: 0 };
        for (const e of events) {
          const r = navMotion(s, e);
          expect(r.state.attempt).toBeGreaterThanOrEqual(s.attempt);
          if ((e.type === "landed" || e.type === "timed-out") && e.attempt !== s.attempt) {
            expect(r.state).toBe(s);
            expect(r.effects).toEqual([]);
          }
          if ((e.type === "toggle" || e.type === "set") && e.reduced && r.state !== s) {
            expect(r.state.phase === "open" || r.state.phase === "closed").toBe(true);
          }
          s = r.state;
        }
      }),
    );
  });
});
