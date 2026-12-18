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
    expect(container.querySelector('[data-role="user"]')?.className).toContain("items-end");
    expect(container.querySelector('[data-role="user"] > div')?.className).toContain("bg-layer-2");
    expect(container.querySelector("[data-markdown] strong")?.textContent).toBe("world");
    for (const s of ["Reasoning", "read", "completed", "file body", "a.png", "Conversation compacted", "Finished: stop"])
      expect(text).toContain(s);
    expect(container.querySelectorAll("article")).toHaveLength(2);
  });
  it("toggles a tool card and shows status and duration", () => {
    const p = { ...part("t", "m", 0, "tool", { tool: "bash", status: "completed", input: "ls" }), time_created: 1000, time_updated: 1250 };
    const { container } = render(() => <Timeline messages={[msg("m", 1)]} parts={{ m: [p] }} />);
    const card = container.querySelector('[data-part="tool"]') as HTMLElement;
    expect(card.getAttribute("data-state")).toBe("closed");
    expect(card.querySelector("[data-tool-duration]")?.textContent).toBe("250ms");
    expect(card.querySelector('[data-icon="completed"]')).not.toBeNull();
    (card.querySelector("button") as HTMLButtonElement).click();
    expect(card.getAttribute("data-state")).toBe("open");
  });
  it("links subagent and task rows to the child session", () => {
    const parts = {
      m: [
        part("a", "m", 0, "tool", { tool: "subagent", status: "running", metadata: { session_id: "child1" } }),
        part("b", "m", 1, "tool", { tool: "task", status: "completed", metadata: { session_id: "child2" } }),
        part("c", "m", 2, "tool", { tool: "read", status: "completed", metadata: { session_id: "nope" } }),
        part("d", "m", 3, "tool", { tool: "subagent", status: "pending" }),
      ],
    };
    const { container } = render(() => <Timeline messages={[msg("m", 1)]} parts={parts} />);
    const links = [...container.querySelectorAll("a[data-child-session]")].map((a) => a.getAttribute("href"));
    expect(links).toEqual(["/session/child1", "/session/child2"]);
  });
  it("shows preparing calls, synthetic notes, and retry and compaction notes", () => {
    const synthetic: Message = { ...msg("u2", 2, "user"), synthetic: true };
    const parts = {
      u2: [part("s1", "u2", 0, "text", { text: "Continue from where the reply stopped." })],
      m3: [part("x", "m3", 0, "tool", { tool: "read", status: "running" })],
    };
    const live = {
      preparing: [
        { partId: "x", messageId: "m3", callId: "c0", tool: "read", input: "" },
        { partId: "y", messageId: "m3", callId: "c1", tool: "write", input: '{"path":"a' },
        { partId: "z", messageId: "m9", callId: "c2", tool: "shell", input: "" },
      ],
      retry: { attempt: 3, delayMs: 5000, at: Date.now() + 5000, error: "overloaded" },
      compaction: { status: "failed" as const, reason: "auto", error: "too long" },
    };
    const { container } = render(() => (
      <Timeline messages={[msg("u1", 1, "user"), synthetic, msg("m3", 3)]} parts={parts} live={live} />
    ));
    const note = container.querySelector('[data-note="synthetic"]');
    expect(note?.textContent).toBe("Continue from where the reply stopped.");
    expect(note?.className).toContain("text-fg-faint");
    expect(container.querySelector('[data-synthetic] [class*="bg-layer-2"]')).toBeNull();
    // The call whose part exists shows the part only; the others show as preparing.
    const rows = [...container.querySelectorAll("[data-preparing]")].map((r) => r.getAttribute("data-preparing"));
    expect(rows).toEqual(["y", "z"]);
    expect(container.querySelector('[data-preparing="y"] [data-tool-input]')?.textContent).toBe('{"path":"a');
    expect(container.querySelector('[data-preparing="y"] [data-tool-status]')?.textContent).toBe("preparing");
    expect(container.querySelector('[data-note="retry"]')?.textContent).toMatch(/Retrying in [45]s \(attempt 3\)…/);
    expect(container.querySelector('[data-note="compaction"]')?.textContent).toBe("Compaction failed: too long");
  });
  it("shows Jump to latest after scrolling away from the bottom", () => {
    const { container, queryByLabelText } = render(() => <Timeline messages={[msg("m", 1)]} parts={{}} />);
    expect(queryByLabelText("Jump to latest")).toBeNull();
    const el = container.querySelector("[data-timeline]") as HTMLElement;
    Object.defineProperty(el, "scrollHeight", { value: 1000 });
    Object.defineProperty(el, "clientHeight", { value: 100 });
    el.scrollTop = 0;
    el.dispatchEvent(new Event("scroll"));
    expect(queryByLabelText("Jump to latest")).not.toBeNull();
  });
  it("reports the follow state instead when the screen owns the jump button", () => {
    const seen: boolean[] = [];
    const { container, queryByLabelText } = render(() => (
      <Timeline messages={[msg("m", 1)]} parts={{}} onFollowingChange={(f) => seen.push(f)} />
    ));
    const el = container.querySelector("[data-timeline]") as HTMLElement;
    Object.defineProperty(el, "scrollHeight", { value: 1000 });
    Object.defineProperty(el, "clientHeight", { value: 100 });
    el.scrollTop = 0;
    el.dispatchEvent(new Event("scroll"));
    expect(seen.at(-1)).toBe(false);
    expect(queryByLabelText("Jump to latest")).toBeNull();
  });
});
