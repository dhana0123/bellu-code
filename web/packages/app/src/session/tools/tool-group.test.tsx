import type { Part } from "@bellucode/client";
import { fireEvent, render } from "@solidjs/testing-library";
import { createSignal, Show } from "solid-js";
import { afterEach, describe, expect, it, vi } from "vitest";
import { createExpansionMemory, ExpansionContext } from "../logic/expansion";
import { DEFAULT_SETTINGS, updateTimelineSettings, type Verbosity } from "../logic/timeline-settings";
import { ToolGroup } from "./tool-group";
import { FollowContext } from "../follow-context";

const tool = (id: string, name: string, status: string, extra: Record<string, unknown> = {}): Part => ({
  id, message_id: "m", ordinal: 0, type: "tool", data: { tool: name, status, input: {}, ...extra }, session_id: "s", time_created: 1, time_updated: 1,
});
const toggle = (c: HTMLElement) => c.querySelector("button") as HTMLButtonElement;

describe("ToolGroup", () => {
  it("is collapsed with the summary as its accessible name, and toggles", () => {
    const { container } = render(() => <ToolGroup parts={[tool("a", "read", "completed"), tool("b", "grep", "completed"), tool("c", "shell", "completed")]} />);
    const btn = toggle(container);
    expect(btn.getAttribute("aria-expanded")).toBe("false");
    expect(btn.textContent).toBe("Explored: 1 read, 1 search, 1 shell");
    expect(container.querySelector("[data-group-spinner]")).toBeNull();
    expect(container.querySelector("[data-group-failed]")).toBeNull();
    expect(container.querySelectorAll('[data-part="tool"], [data-part="read"]').length).toBeGreaterThan(0);
    btn.click();
    expect(btn.getAttribute("aria-expanded")).toBe("true");
    expect(container.querySelector('[data-state="open"]')).not.toBeNull();
    btn.click();
    expect(btn.getAttribute("aria-expanded")).toBe("false");
  });

  it("keeps its expansion while a running child completes, and drops the spinner", () => {
    const [parts, setParts] = createSignal([tool("a", "read", "completed"), tool("b", "shell", "running")]);
    const { container } = render(() => <ToolGroup parts={parts()} />);
    toggle(container).click();
    expect(container.querySelector("[data-group-running]")?.textContent).toBe("shell");
    expect(container.querySelector("[data-group-spinner]")).not.toBeNull();
    const card = container.querySelector('[data-part="tool"]');
    setParts([tool("a", "read", "completed"), { ...tool("b", "shell", "completed"), time_updated: 2 }, tool("c", "shell", "running")]);
    expect(toggle(container).getAttribute("aria-expanded")).toBe("true");
    expect(container.querySelector("[data-group-running]")?.textContent).toBe("shell");
    expect(toggle(container).textContent).toBe("Exploring: 1 read, 2 shells");
    expect(container.querySelector('[data-part="tool"]')).not.toBeNull();
    setParts([tool("a", "read", "completed"), tool("b", "shell", "completed"), tool("c", "shell", "completed")]);
    expect(container.querySelector("[data-group-spinner]")).toBeNull();
    expect(toggle(container).getAttribute("aria-expanded")).toBe("true");
    expect(card).not.toBeNull();
  });

  it("keeps the user's open state across a remount in the same session view", () => {
    const memory = createExpansionMemory();
    const parts = [tool("a", "read", "completed"), tool("b", "grep", "completed")];
    const [mounted, setMounted] = createSignal(true);
    const { container } = render(() => (
      <ExpansionContext.Provider value={memory}>
        <Show when={mounted()}>
          <ToolGroup parts={parts} />
        </Show>
      </ExpansionContext.Provider>
    ));
    toggle(container).click();
    setMounted(false);
    setMounted(true);
    expect(toggle(container).getAttribute("aria-expanded")).toBe("true");
  });

  it("shows a danger failed-count badge", () => {
    const { container } = render(() => <ToolGroup parts={[tool("a", "read", "error"), tool("b", "shell", "error"), tool("c", "shell", "completed")]} />);
    const badge = container.querySelector("[data-group-failed]") as HTMLElement;
    expect(badge.textContent).toBe("2 failed");
    expect(badge.className).toContain("text-danger");
  });
  it("shows a pinned failed tool in a closed group as a collapsed danger row", () => {
    const failed = tool("f", "glob", "error", { error: "boom", input: { pattern: "*" } });
    const { container } = render(() => <ToolGroup parts={[tool("a", "read", "completed"), failed]} pinned={[failed]} />);
    expect(toggle(container).getAttribute("aria-expanded")).toBe("false");
    expect(container.querySelector("[data-group-pinned]")).toBeNull();
    const failedRows = container.querySelector("[data-group-failed-rows]") as HTMLElement;
    expect(failedRows.querySelectorAll("[data-inline-row]")).toHaveLength(1);
    expect(failedRows.querySelector("[data-inline-row]")?.className).toContain("text-danger");
    expect(container.querySelector('[data-part="tool-error"]')).toBeNull();
    fireEvent.click(container.querySelector("[data-error-toggle]")!);
    expect(container.querySelectorAll('[data-part="tool-error"]')).toHaveLength(1);
  });
  describe("verbosity and pinned parts", () => {
    const setVerbosity = (verbosity: Verbosity) => updateTimelineSettings((x) => ({ ...x, verbosity }));
    afterEach(() => updateTimelineSettings(() => ({ ...DEFAULT_SETTINGS })));
    const two = () => [tool("a", "read", "completed"), tool("b", "grep", "completed")];
    it("labels a finished group Explored and a running group Exploring", () => {
      const done = render(() => <ToolGroup parts={two()} />);
      expect(toggle(done.container).textContent).toBe("Explored: 1 read, 1 search");
      const run = render(() => <ToolGroup parts={[tool("a", "read", "completed"), tool("b", "grep", "running")]} />);
      expect(toggle(run.container).textContent).toBe("Exploring: 1 read, 1 search");
    });
    it("is closed at Medium and open at High", () => {
      setVerbosity("medium");
      const m = render(() => <ToolGroup parts={two()} />);
      expect(toggle(m.container).getAttribute("aria-expanded")).toBe("false");
      expect(m.container.querySelector("[data-tool-group]")?.getAttribute("data-state")).toBe("closed");
      m.unmount();
      setVerbosity("high");
      const h = render(() => <ToolGroup parts={two()} />);
      expect(toggle(h.container).getAttribute("aria-expanded")).toBe("true");
      expect(h.container.querySelector("[data-tool-group]")?.getAttribute("data-state")).toBe("open");
    });
    it("lets the user close a High group and remembers it under group:<firstId> across a remount", () => {
      setVerbosity("high");
      const memory = createExpansionMemory();
      const [mounted, setMounted] = createSignal(true);
      const { container } = render(() => (
        <ExpansionContext.Provider value={memory}>
          <Show when={mounted()}>
            <ToolGroup parts={two()} />
          </Show>
        </ExpansionContext.Provider>
      ));
      toggle(container).click();
      expect(memory.get("group:a")).toBe(false);
      setMounted(false);
      setMounted(true);
      expect(toggle(container).getAttribute("aria-expanded")).toBe("false");
    });
    const pinnedPart = { ...tool("p", "read", "awaiting_permission") };
    const pinnedCount = (c: HTMLElement) => c.querySelectorAll('[data-part="tool"]').length;
    it("shows a pinned part below the header while closed", () => {
      const { container } = render(() => <ToolGroup parts={[tool("a", "read", "completed"), pinnedPart]} pinned={[pinnedPart]} />);
      expect(container.querySelector("[data-group-pinned]")).not.toBeNull();
      expect(container.querySelectorAll("[data-group-pinned] [data-part=\"tool\"]")).toHaveLength(1);
    });
    it("shows a pinned part once, among the children, while open", () => {
      const { container } = render(() => <ToolGroup parts={[tool("a", "read", "completed"), pinnedPart]} pinned={[pinnedPart]} />);
      toggle(container).click();
      expect(container.querySelector("[data-group-pinned]")).toBeNull();
      // One card for "a" and one for the pinned part, no extra copy below the header.
      expect(pinnedCount(container)).toBe(2);
    });
  });
});

describe("ToolGroup follow anchor", () => {
  it("runs the toggle through the provided anchor with the pressed header", () => {
    const anchor = vi.fn((_h: HTMLElement, run: () => void) => run());
    const { container } = render(() => <FollowContext.Provider value={anchor}>{<ToolGroup parts={[tool("a", "read", "completed"), tool("b", "grep", "completed")]} />}</FollowContext.Provider>);
    const btn = container.querySelector("button") as HTMLButtonElement;
    btn.click();
    expect(anchor).toHaveBeenCalledTimes(1);
    expect(anchor.mock.calls[0][0]).toBe(btn);
    expect(btn.getAttribute("aria-expanded")).toBe("true");
  });
  it("still toggles without a provider", () => {
    const { container } = render(() => <ToolGroup parts={[tool("a", "read", "completed"), tool("b", "grep", "completed")]} />);
    const btn = container.querySelector("button") as HTMLButtonElement;
    btn.click();
    expect(btn.getAttribute("aria-expanded")).toBe("true");
  });
});
