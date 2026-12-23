import type { Part } from "@bellucode/client";
import { render } from "@solidjs/testing-library";
import { createSignal, Show } from "solid-js";
import { describe, expect, it } from "vitest";
import { createExpansionMemory, ExpansionContext } from "../logic/expansion";
import { ToolGroup } from "./tool-group";

const tool = (id: string, name: string, status: string): Part => ({
  id, message_id: "m", ordinal: 0, type: "tool", data: { tool: name, status, input: {} }, session_id: "s", time_created: 1, time_updated: 1,
});
const toggle = (c: HTMLElement) => c.querySelector("button") as HTMLButtonElement;

describe("ToolGroup", () => {
  it("is collapsed with the summary as its accessible name, and toggles", () => {
    const { container } = render(() => <ToolGroup parts={[tool("a", "read", "completed"), tool("b", "grep", "completed"), tool("c", "shell", "completed")]} />);
    const btn = toggle(container);
    expect(btn.getAttribute("aria-expanded")).toBe("false");
    expect(btn.textContent).toBe("Explored 1 file, 1 search · Ran 1 tool");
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
    expect(toggle(container).textContent).toBe("Explored 1 file · Ran 2 tools");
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
});
