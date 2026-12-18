import { describe, expect, it } from "vitest";
import type { Message } from "@bellucode/client";
import { WINDOW_SIZE, windowedTurns, windowToReveal } from "./render-window";
import type { Turn } from "./rows";

const turns = (n: number): Turn[] =>
  Array.from({ length: n }, (_, i) => ({ kind: "user", message: { id: `m${i}`, role: "user", seq: i, session_id: "s", time_created: 0 } as Message }));

describe("windowedTurns", () => {
  it("keeps the most recent turns when the window is smaller than the count", () => {
    const { shown, hidden } = windowedTurns(turns(100), 60);
    expect(shown).toHaveLength(60);
    expect(hidden).toBe(40);
    expect(shown[0]).toEqual(turns(100)[40]);
    expect(shown[59]).toEqual(turns(100)[99]);
  });
  it("shows everything when the window covers all turns", () => {
    expect(windowedTurns(turns(10), 60)).toMatchObject({ hidden: 0, shown: turns(10) });
    expect(windowedTurns(turns(60), 60).hidden).toBe(0);
  });
  it("defaults to 60 and grows by 60", () => {
    expect(windowedTurns(turns(200)).shown).toHaveLength(WINDOW_SIZE);
    expect(windowedTurns(turns(200), WINDOW_SIZE + 60).hidden).toBe(80);
    expect(windowedTurns(turns(200), WINDOW_SIZE + 120).hidden).toBe(20);
  });
  it("handles empty input", () => {
    expect(windowedTurns([], 60)).toEqual({ shown: [], hidden: 0 });
  });
});

describe("windowToReveal", () => {
  it("keeps the window when the turn is already mounted", () => {
    expect(windowToReveal(100, 50, 60)).toBe(60);
  });
  it("grows in steps of 60 until the turn is mounted", () => {
    expect(windowToReveal(200, 100, 60)).toBe(120);
    expect(windowToReveal(200, 0, 60)).toBe(240);
  });
  it("ignores an unknown turn", () => {
    expect(windowToReveal(100, -1, 60)).toBe(60);
  });
});
