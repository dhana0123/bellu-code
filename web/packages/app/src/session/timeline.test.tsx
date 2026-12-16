import type { Message, Part } from "@bellucode/client";
import { render } from "@solidjs/testing-library";
import fc from "fast-check";
import { describe, expect, it } from "vitest";
import { renderMarkdown } from "./markdown";
import { describePart } from "./parts";
import { Timeline } from "./timeline";

const msg = (id: string, seq: number, role = "assistant"): Message => ({ id, role, seq, session_id: "s", time_created: 1 });
const part = (id: string, message_id: string, ordinal: number, type: string, data: unknown): Part => ({
  id, message_id, ordinal, type, data, session_id: "s", time_created: 1, time_updated: 1,
});

describe("renderMarkdown", () => {
  it("renders inline and block LaTeX with KaTeX", () => {
    expect(renderMarkdown("area $x^2$ here")).toContain("katex");
    expect(renderMarkdown("$$\n\\frac{a}{b}\n$$")).toContain("katex-display");
  });
  it("leaves prices as text", () => {
    expect(renderMarkdown("costs $5 and $6")).not.toContain("katex");
  });
  it("does not throw on invalid LaTeX", () => {
    expect(() => renderMarkdown("$\\frac{$")).not.toThrow();
  });
  it("escapes raw HTML and drops unsafe links", () => {
    const html = renderMarkdown("<script>alert(1)</script>\n\n[x](javascript:alert(1))");
    expect(html).not.toContain("<script>");
    expect(html).not.toContain("javascript:");
  });
  it("never emits a raw tag from arbitrary text", () => {
    fc.assert(
      fc.property(fc.string(), (s) => {
        const html = renderMarkdown(s.replace(/[*_`#>\-[\]()!$\\|~:+]/g, ""));
        expect(html).not.toMatch(/<(script|img|iframe)\b/i);
      }),
    );
  });
});

describe("describePart", () => {
  it("decodes tool parts with status, input, output and error", () => {
    const v = describePart(part("p", "m", 0, "tool", { tool: "bash", status: "error", input: { cmd: "ls" }, error: "boom" }));
    expect(v).toMatchObject({ kind: "tool", tool: "bash", status: "error", error: "boom" });
    expect(v.kind === "tool" && v.input).toContain("ls");
  });
  it("degrades on malformed or unknown data", () => {
    expect(describePart(part("p", "m", 0, "text", null))).toEqual({ kind: "text", id: "p", text: "" });
    expect(describePart(part("p", "m", 0, "weird", 1)).kind).toBe("unknown");
  });
});

describe("Timeline", () => {
  it("shows every part type in order", () => {
    const parts = {
      m1: [part("a", "m1", 0, "text", { text: "hello **world**" })],
      m2: [
        part("b", "m2", 0, "reasoning", { text: "thinking" }),
        part("c", "m2", 1, "tool", { tool: "read", status: "completed", input: { p: 1 }, output: "file body" }),
        part("d", "m2", 2, "attachment", { name: "a.png" }),
        part("e", "m2", 3, "compaction", { summary: "earlier" }),
        part("f", "m2", 4, "finish", { reason: "stop" }),
      ],
    };
    const { container } = render(() => <Timeline messages={[msg("m1", 1, "user"), msg("m2", 2)]} parts={parts} />);
    const text = container.textContent ?? "";
    expect(container.querySelector("strong")?.textContent).toBe("You");
    expect(container.querySelector("[data-markdown] strong")?.textContent).toBe("world");
    for (const s of ["Reasoning", "read", "completed", "file body", "a.png", "Conversation compacted", "Finished: stop"])
      expect(text).toContain(s);
    expect(container.querySelectorAll("article")).toHaveLength(2);
  });
});
