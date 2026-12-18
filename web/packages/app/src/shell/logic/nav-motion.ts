export type NavPhase = "open" | "opening" | "closing" | "closed";
export interface NavMotion {
  phase: NavPhase;
  attempt: number;
}
export type NavEvent =
  | { type: "toggle"; reduced: boolean }
  | { type: "set"; open: boolean; reduced: boolean }
  | { type: "landed"; attempt: number }
  | { type: "timed-out"; attempt: number };
export type NavEffect =
  | { type: "start-timeout"; attempt: number; ms: 1500 }
  | { type: "clear-timeout" }
  | { type: "fade-in" };

const isOpenTarget = (p: NavPhase) => p === "open" || p === "opening";

export function navMotion(s: NavMotion, e: NavEvent): { state: NavMotion; effects: NavEffect[] } {
  if (e.type === "landed" || e.type === "timed-out") {
    if (e.attempt !== s.attempt || (s.phase !== "opening" && s.phase !== "closing")) {
      return { state: s, effects: [] };
    }
    return {
      state: { ...s, phase: s.phase === "opening" ? "open" : "closed" },
      effects: [{ type: "clear-timeout" }],
    };
  }
  const wantOpen = e.type === "toggle" ? !isOpenTarget(s.phase) : e.open;
  if (isOpenTarget(s.phase) === wantOpen) return { state: s, effects: [] };
  const attempt = s.attempt + 1;
  if (e.reduced) {
    return {
      state: { phase: wantOpen ? "open" : "closed", attempt },
      effects: wantOpen ? [{ type: "clear-timeout" }, { type: "fade-in" }] : [{ type: "clear-timeout" }],
    };
  }
  return {
    state: { phase: wantOpen ? "opening" : "closing", attempt },
    effects: [{ type: "start-timeout", attempt, ms: 1500 }],
  };
}

export const navPresent = (p: NavPhase) => p !== "closed";
