import { describe, expect, it } from "vitest";
import type { Message, Part } from "@bellucode/client";
import { activeMark, marksFor, sampleMarks, type NavMark } from "./navigator";

const msg = (id: string, role: string, over: Partial<Message> = {}): Message => ({ id, role, seq: 0, session_id: "s", time_created: 0, ...over });
const text = (id: string, t: string): Part => ({ id, type: "text", data: { text: t } }) as unknown as Part;
const mk = (n: number): NavMark[] => Array.from({ length: n }, (_, i) => ({ messageId: `m${i}`, prompt: "", changedFiles: [] }));

describe("marksFor", () => {
  it("marks user messages only, skipping synthetic and hidden ones", () => {
    const messages = [msg("u1", "user"), msg("a1", "assistant", { changed_files: ["a.ts"] }), msg("u2", "user", { synthetic: true }), msg("u3", "user"), msg("u4", "user")];
    const marks = marksFor(messages, { u1: [text("p", "x".repeat(300))] }, new Set(["u4"]));
    expect(marks.map((m) => m.messageId)).toEqual(["u1", "u3"]);
    expect(marks[0]!.prompt).toHaveLength(200);
    expect(marks[0]!.changedFiles).toEqual(["a.ts"]);
  });
});

describe("sampleMarks", () => {
  it("returns all marks when within max", () => expect(sampleMarks(mk(5), null, 200)).toHaveLength(5));
  it("caps at max and keeps first, last and current", () => {
    const out = sampleMarks(mk(500), "m137", 200);
    expect(out.length).toBeLessThanOrEqual(200);
    const ids = out.map((m) => m.messageId);
    expect(ids).toContain("m0");
    expect(ids).toContain("m499");
    expect(ids).toContain("m137");
  });
});

describe("activeMark", () => {
  it("returns the id when it is a mark, else null", () => {
    expect(activeMark(mk(3), "m1")).toBe("m1");
    expect(activeMark(mk(3), "zz")).toBeNull();
    expect(activeMark(mk(3), null)).toBeNull();
  });
});
