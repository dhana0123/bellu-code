import type { Message, Part } from "@bellucode/client";
import { fireEvent, render, waitFor } from "@solidjs/testing-library";
import fc from "fast-check";
import { createSignal } from "solid-js";
import { afterEach, describe, expect, it } from "vitest";
import { DEFAULT_SETTINGS, updateTimelineSettings, type TimelineSettings } from "./logic/timeline-settings";
import { renderMarkdown } from "./markdown";
import { describePart } from "./parts";
import { Timeline } from "./timeline";
import { MemoryRouter, Route, useLocation } from "@solidjs/router";
import { DockProvider, useDock } from "../shell/right-dock";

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

describe("Timeline fork action", () => {
  const done = (id: string, seq: number): Message => ({ ...msg(id, seq), time_completed: 5 });
  const fork = (c: HTMLElement) => c.querySelector<HTMLButtonElement>('button[aria-label="Fork from here"]')!;
  it("calls onFork with the reply when activated", () => {
    const seen: string[] = [];
    const { container } = render(() => (
      <Timeline messages={[msg("u", 1, "user"), done("a", 2)]} parts={{}} onFork={(m) => seen.push(m.id)} />
    ));
    fireEvent.click(fork(container));
    expect(seen).toEqual(["a"]);
  });
  it("is busy and disabled while the fork is pending", () => {
    const seen: string[] = [];
    const { container } = render(() => (
      <Timeline messages={[done("a", 2)]} parts={{}} onFork={(m) => seen.push(m.id)} forking />
    ));
    expect(fork(container).getAttribute("aria-busy")).toBe("true");
    expect(fork(container).disabled).toBe(true);
    fireEvent.click(fork(container));
    expect(seen).toEqual([]);
  });
  it("is idle and enabled otherwise", () => {
    const { container } = render(() => <Timeline messages={[done("a", 2)]} parts={{}} onFork={() => {}} />);
    expect(fork(container).hasAttribute("aria-busy")).toBe(false);
    expect(fork(container).disabled).toBe(false);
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
    for (const s of ["Thinking…", "Explored: 1 read", "file body", "a.png", "Conversation compacted", "Finished: stop"])
      expect(text).toContain(s);
    expect(container.querySelectorAll("article")).toHaveLength(2);
  });
  it("toggles a tool card and shows status and duration", () => {
    const p = { ...part("t", "m", 0, "tool", { tool: "custom_tool", status: "completed", input: "ls" }), time_created: 1000, time_updated: 1250 };
    const { container } = render(() => <Timeline messages={[msg("m", 1)]} parts={{ m: [p] }} />);
    const card = container.querySelector('[data-part="tool"]') as HTMLElement;
    expect(card.getAttribute("data-state")).toBe("closed");
    expect(card.querySelector("[data-tool-duration]")?.textContent).toBe("250ms");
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
      shellOutput: {},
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
describe("Timeline layout", () => {
  const set = (change: (s: TimelineSettings) => TimelineSettings) => updateTimelineSettings(change);
  afterEach(() => set(() => ({ ...DEFAULT_SETTINGS })));
  // One fixed turn: a thought, two exploration tools, a shell command, then the answer.
  const turn = () => ({
    m: [
      part("th", "m", 0, "reasoning", { text: "**Plan**\n\nlook around", time_start: 1000, time_end: 3500 }),
      part("a", "m", 1, "tool", { tool: "read", status: "completed" }),
      part("b", "m", 2, "tool", { tool: "grep", status: "completed" }),
      part("c", "m", 3, "tool", { tool: "shell", status: "completed" }),
      part("t", "m", 4, "text", { text: "all done" }),
    ],
  });
  const mount = (parts: Record<string, Part[]> = turn(), extra: { openCallIds?: Set<string> } = {}) =>
    render(() => <Timeline messages={[msg("m", 1)]} parts={parts} {...extra} />);
  it("Low wraps the run of work in one closed Activity_Row and keeps the answer outside", () => {
    set((s) => ({ ...s, verbosity: "low" }));
    const { container } = mount();
    const rows = container.querySelectorAll("[data-activity-row]");
    expect(rows).toHaveLength(1);
    expect(rows[0]!.getAttribute("data-state")).toBe("closed");
    expect(container.querySelector("[data-activity-summary]")?.textContent).toBe("1 command, 1 thought, 1 read, 1 tool");
    expect(container.querySelector("[data-activity-row]")?.textContent).not.toContain("all done");
    expect(container.textContent).toContain("all done");
    // Grouping auto nests the exploration group inside the activity row.
    expect(container.querySelectorAll("[data-activity-row] [data-tool-group]")).toHaveLength(1);
  });
  it("Low with grouping none nests each exploration tool as its own row", () => {
    set((s) => ({ ...s, verbosity: "low", grouping: "none" }));
    const { container } = mount();
    expect(container.querySelector("[data-tool-group]")).toBeNull();
    expect(container.querySelectorAll('[data-activity-row] [data-part="tool"]')).toHaveLength(3);
  });
  it("Medium shows the thought, a closed exploration group and the shell tool as separate rows", () => {
    set((s) => ({ ...s, verbosity: "medium" }));
    const { container } = mount();
    expect(container.querySelector("[data-activity-row]")).toBeNull();
    expect(container.querySelectorAll('[data-part="reasoning"]')).toHaveLength(1);
    const group = container.querySelector("[data-tool-group]")!;
    expect(group.getAttribute("data-state")).toBe("closed");
    expect(group.querySelector("[data-group-summary]")?.textContent).toBe("Explored: 1 read, 1 search");
    expect(container.querySelectorAll("[data-tool-group]")).toHaveLength(1);
    const own = [...container.querySelectorAll('[data-part="tool"]')].filter((el) => !el.closest("[data-tool-group]"));
    expect(own).toHaveLength(1);
    expect(container.textContent).toContain("all done");
  });
  it("High opens the exploration group", () => {
    set((s) => ({ ...s, verbosity: "high" }));
    const { container } = mount();
    expect(container.querySelector("[data-activity-row]")).toBeNull();
    expect(container.querySelector("[data-tool-group]")?.getAttribute("data-state")).toBe("open");
  });
  it("follows a Thinking setting at mount: show opens the thought, hide collapses it", () => {
    set((s) => ({ ...s, thinking: "show" }));
    const a = mount();
    expect(a.container.querySelector('[data-part="reasoning"]')?.getAttribute("data-state")).toBe("open");
    a.unmount();
    set((s) => ({ ...s, thinking: "hide" }));
    const b = mount();
    expect(b.container.querySelector('[data-part="reasoning"]')?.getAttribute("data-state")).toBe("closed");
    expect(b.container.querySelector("[data-thought-label]")?.textContent).toBe("Plan");
    expect(b.container.querySelector("[data-thought-duration]")?.textContent).toBe("2s");
  });
  it("keeps a toggled group open when the timeline rebuilds its rows", () => {
    const [parts, setParts] = createSignal(turn());
    const { container } = render(() => <Timeline messages={[msg("m", 1)]} parts={parts()} />);
    (container.querySelector("[data-tool-group] button") as HTMLButtonElement).click();
    expect(container.querySelector("[data-tool-group]")?.getAttribute("data-state")).toBe("open");
    setParts({ m: [...turn().m, part("u", "m", 5, "text", { text: "more" })] });
    expect(container.querySelector("[data-tool-group]")?.getAttribute("data-state")).toBe("open");
  });
  it("shows a failed tool's badge on a closed group", () => {
    const parts = { m: [part("a", "m", 0, "tool", { tool: "read", status: "error", error: "nope" }), part("b", "m", 1, "tool", { tool: "grep", status: "completed" })] };
    const { container } = mount(parts);
    expect(container.querySelector("[data-group-failed]")?.textContent).toBe("1 failed");
  });
  it("keeps a pinned part visible under a closed Low Activity_Row", () => {
    set((s) => ({ ...s, verbosity: "low" }));
    const parts = { m: [part("a", "m", 0, "tool", { tool: "shell", status: "completed" }), part("p", "m", 1, "tool", { tool: "shell", status: "awaiting_permission" })] };
    const { container } = mount(parts);
    expect(container.querySelector("[data-activity-row]")?.getAttribute("data-state")).toBe("closed");
    expect(container.querySelectorAll('[data-activity-pinned] [data-part="tool"]')).toHaveLength(1);
  });
  it("shows an open question as its own row outside any group", () => {
    set((s) => ({ ...s, verbosity: "low" }));
    const q = { ...part("q", "m", 1, "tool", { tool: "question", status: "running" }), call_id: "call_1" };
    const { container } = mount({ m: [part("a", "m", 0, "tool", { tool: "shell", status: "completed" }), q] }, { openCallIds: new Set(["call_1"]) });
    expect(container.querySelector("[data-activity-row] [data-part=\"question\"]")).toBeNull();
    expect(container.textContent).toContain("question");
  });
  it("renders notice parts", () => {
    const parts = { m: [part("n", "m", 0, "notice", { kind: "reasoning_off", text: "Reasoning was turned off for this turn: nope" })] };
    const { container } = mount(parts);
    expect(container.querySelector('[data-part="notice"]')?.textContent).toBe("Reasoning was turned off for this turn: nope");
  });
  it("renders a synthetic notice message as its own row, whatever the settings", () => {
    const synth: Message = { ...msg("u2", 2, "user"), synthetic: true, notice: { source: "subagent", state: "completed" } } as Message;
    const parts = { u2: [part("s1", "u2", 0, "text", { text: "child finished" })] };
    for (const verbosity of ["low", "medium", "high"] as const) {
      set((s) => ({ ...s, verbosity }));
      const { container, unmount } = render(() => <Timeline messages={[msg("u1", 1, "user"), synth]} parts={parts} />);
      expect(container.querySelector('[data-synthetic] [data-note="synthetic"]')?.textContent).toBe("child finished");
      unmount();
    }
  });
  it("renders a hidden finish as nothing and a stop finish as its own row", () => {
    const hidden = { m: [part("f", "m", 0, "finish", { reason: "tool_calls" })] };
    const a = mount(hidden);
    expect(a.container.querySelector('[data-part="finish"]')).toBeNull();
    expect(a.container.textContent ?? "").not.toContain("Finished");
    a.unmount();
    const stop = { m: [part("f", "m", 0, "finish", { reason: "stop" })] };
    const b = mount(stop);
    expect(b.container.querySelector('[data-part="finish"]')?.textContent).toBe("Finished: stop");
  });
  it("a hidden finish between two exploration tools does not split the group", () => {
    const parts = { m: [part("a", "m", 0, "tool", { tool: "read", status: "completed" }), part("f", "m", 1, "finish", { reason: "tool_calls" }), part("b", "m", 2, "tool", { tool: "grep", status: "completed" })] };
    const { container } = mount(parts);
    expect(container.querySelectorAll("[data-tool-group]")).toHaveLength(1);
  });
});
describe("Timeline link activation", () => {
  const withLinks = () => {
    const m = msg("a", 1);
    const t = part("t1", "a", 0, "text", { text: "see src/a.ts:12 and ses_abc123" });
    const tool = part("t2", "a", 1, "tool", { tool: "read", status: "completed", input: { path: "src/a.ts" } });
    return { m, parts: { a: [t, tool] } };
  };
  const setup = () => {
    const { m, parts } = withLinks();
    let dock: ReturnType<typeof useDock>;
    const Probe = () => {
      dock = useDock();
      return null;
    };
    const r = render(() => (
      <DockProvider>
        <Probe />
        <Timeline messages={[m]} parts={parts} />
      </DockProvider>
    ));
    return { seen: { get: () => dock?.file() }, r };
  };
  it("opens the dock on the file path and line when a file link is clicked", () => {
    const { seen, r } = setup();
    fireEvent.click(r.container.querySelector("[data-file-path]")!);
    expect(seen.get()).toEqual({ path: "src/a.ts", line: 12 });
  });
  it("activates a file link with Enter", () => {
    const { seen, r } = setup();
    fireEvent.keyDown(r.container.querySelector("[data-file-path]")!, { key: "Enter" });
    expect(seen.get()).toEqual({ path: "src/a.ts", line: 12 });
  });
  it("navigates to the session when a session link is clicked", async () => {
    const { m, parts } = withLinks();
    let loc = () => "";
    const Probe = () => {
      const l = useLocation();
      loc = () => l.pathname;
      return null;
    };
    const r = render(() => (
      <MemoryRouter root={(p) => (<>{p.children}<Probe /></>)}>
        <Route path="/" component={() => <Timeline messages={[m]} parts={parts} />} />
        <Route path="*" component={() => null} />
      </MemoryRouter>
    ));
    const link = await r.findByRole("link", { name: "ses_abc123" });
    fireEvent.click(link);
    await waitFor(() => expect(loc()).toBe("/session/ses_abc123"));
  });
  it("does nothing without dock or router context", () => {
    const { m, parts } = withLinks();
    const r = render(() => <Timeline messages={[m]} parts={parts} />);
    expect(() => fireEvent.click(r.container.querySelector("[data-file-path]")!)).not.toThrow();
  });
});

describe("Timeline separators", () => {
  const DAY = 86_400_000;
  const at = (m: Message, t: number): Message => ({ ...m, time_created: t });
  const base = new Date(2024, 5, 10, 12).getTime();
  const seps = (c: HTMLElement) => [...c.querySelectorAll<HTMLElement>('[role="separator"]')];
  it("renders a date separator across a day change", () => {
    const messages = [at(msg("u1", 1, "user"), base - 2 * DAY), at(msg("u2", 2, "user"), base)];
    const { container } = render(() => <Timeline messages={messages} parts={{}} />);
    const found = seps(container).filter((s) => s.getAttribute("data-separator") === "date");
    expect(found.length).toBeGreaterThanOrEqual(1);
    expect(found[found.length - 1]!.textContent).toBeTruthy();
    expect(found[0]!.hasAttribute("tabindex")).toBe(false);
  });
  it("renders a turn separator after a turn with tools", () => {
    const t = Date.now();
    const messages = [at(msg("u1", 1, "user"), t), at(msg("a1", 2), t), at(msg("u2", 3, "user"), t)];
    const parts = { a1: [part("t", "a1", 0, "tool", { tool: "bash", status: "completed", input: "ls" })] };
    const { container } = render(() => <Timeline messages={messages} parts={parts} />);
    expect(seps(container).map((s) => s.getAttribute("data-separator"))).toEqual(["turn"]);
  });
  it("renders none between same-day turns without tools", () => {
    const t = Date.now();
    const messages = [at(msg("u1", 1, "user"), t), at(msg("a1", 2), t), at(msg("u2", 3, "user"), t)];
    const { container } = render(() => <Timeline messages={messages} parts={{ a1: [part("x", "a1", 0, "text", { text: "hi" })] }} />);
    expect(seps(container)).toHaveLength(0);
  });
});
