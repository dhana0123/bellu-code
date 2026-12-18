import type { Message } from "@bellucode/client";
import { describe, expect, it } from "vitest";
import { dateLabel, separatorBefore } from "./separators";

const at = (y: number, m: number, d: number, h = 12) => new Date(y, m, d, h).getTime();
const msg = (id: string, role: string, t: number, extra: Partial<Message> = {}): Message => ({ id, role, seq: 1, session_id: "s", time_created: t, ...extra }) as Message;

const now = at(2025, 5, 15);

describe("separatorBefore", () => {
  it("skips the first message when it is today, marks it when not", () => {
    expect(separatorBefore(null, msg("a", "user", now), false, now)).toBeNull();
    expect(separatorBefore(null, msg("a", "user", at(2025, 5, 10)), false, now)).toBe("date");
  });
  it("draws a date separator when the day changes", () => {
    expect(separatorBefore(msg("a", "assistant", at(2025, 5, 14)), msg("b", "user", now), false, now)).toBe("date");
  });
  it("draws a turn separator before a user message after tools or a non-completed outcome", () => {
    const a = msg("a", "assistant", now);
    expect(separatorBefore(a, msg("b", "user", now), true, now)).toBe("turn");
    expect(separatorBefore(msg("a", "assistant", now, { outcome: "failed" }), msg("b", "user", now), false, now)).toBe("turn");
    expect(separatorBefore(msg("a", "assistant", now, { outcome: "completed" }), msg("b", "user", now), false, now)).toBeNull();
    expect(separatorBefore(a, msg("b", "assistant", now), true, now)).toBeNull();
  });
  it("prefers date over turn", () => {
    expect(separatorBefore(msg("a", "assistant", at(2025, 5, 14)), msg("b", "user", now), true, now)).toBe("date");
  });
  it("never draws before a synthetic message", () => {
    expect(separatorBefore(msg("a", "assistant", at(2025, 5, 1)), msg("b", "user", now, { synthetic: true }), true, now)).toBeNull();
  });
});

describe("dateLabel", () => {
  it("labels today and yesterday", () => {
    expect(dateLabel(at(2025, 5, 15, 1), now, "en-US")).toBe("Today");
    expect(dateLabel(at(2025, 5, 14, 23), now, "en-US")).toBe("Yesterday");
  });
  it("formats older dates for the locale", () => {
    expect(dateLabel(at(2025, 0, 3), now, "en-US")).toBe("Jan 3, 2025");
  });
});
