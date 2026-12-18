import type { Turn } from "./rows";

/** Turns mounted at first, and how many more each "Show earlier" adds. */
export const WINDOW_SIZE = 60;

/** The most recent `windowSize` turns, and how many earlier turns stay unmounted. */
export function windowedTurns(turns: readonly Turn[], windowSize: number = WINDOW_SIZE): { shown: Turn[]; hidden: number } {
  const size = Math.max(0, Math.floor(windowSize));
  const hidden = Math.max(0, turns.length - size);
  return { shown: turns.slice(hidden), hidden };
}

/** The window size that mounts the turn at `index`: grown in steps of WINDOW_SIZE, never shrunk. */
export function windowToReveal(turnCount: number, index: number, current: number): number {
  if (index < 0 || index >= turnCount) return current;
  const needed = turnCount - index;
  if (needed <= current) return current;
  return current + Math.ceil((needed - current) / WINDOW_SIZE) * WINDOW_SIZE;
}
