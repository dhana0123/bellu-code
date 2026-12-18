import type { Part } from "@bellucode/client";
import { describe, expect, it } from "vitest";
import { copyMarkdown, describePart } from "./parts";

const p = (id: string, type: string, data: Record<string, unknown>) => ({ id, type, data }) as unknown as Part;

describe("copyMarkdown", () => {
  it("joins text parts with one blank line and skips other kinds", () => {
    const parts = [p("1", "text", { text: "one" }), p("2", "reasoning", { text: "hmm" }), p("3", "tool", { tool: "bash" }), p("4", "text", { text: "two\n- x" })];
    expect(copyMarkdown(parts)).toBe("one\n\ntwo\n- x");
  });
  it("is empty without text parts", () => {
    expect(copyMarkdown([])).toBe("");
  });
});
describe("describePart tool metadata", () => {
  it("carries metadata through when present", () => {
    const v = describePart(p("1", "tool", { tool: "bash", metadata: { output: "x", exit: 0 } }));
    expect(v).toMatchObject({ kind: "tool", metadata: { output: "x", exit: 0 } });
  });
  it("omits metadata when absent, an array, or not an object", () => {
    for (const metadata of [undefined, [1], "s", null]) {
      const v = describePart(p("1", "tool", { tool: "bash", metadata }));
      expect(v).not.toHaveProperty("metadata");
    }
  });
});
