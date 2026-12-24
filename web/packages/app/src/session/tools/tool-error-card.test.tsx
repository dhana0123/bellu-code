import type { Part } from "@bellucode/client";
import { fireEvent, render } from "@solidjs/testing-library";
import { createSignal, Show } from "solid-js";
import { describe, expect, it } from "vitest";
import { createExpansionMemory, ExpansionContext } from "../logic/expansion";
import { describePart } from "../parts";
import { ToolCall } from "./tool-call";
import { ToolGroup } from "./tool-group";
import type { ToolView } from "./types";
const tool = (id: string, name: string, status: string, extra: Record<string, unknown> = {}): Part => ({
  id, message_id: "m", ordinal: 0, type: "tool", data: { tool: name, status, input: {}, ...extra }, session_id: "s", time_created: 1, time_updated: 1,
});
const mount = (part: Part) => render(() => <ToolCall part={part} view={describePart(part) as ToolView} />).container;
const card = (c: HTMLElement) => c.querySelector('[data-part="tool-error"]');
describe("tool error card", () => {
  it("shows title, message, tool name and hint with role=alert after a click, and hides them on a second click", () => {
    const c = mount(tool("a", "glob", "error", { error: "bad", input: { pattern: "*.ts" } }));
    expect(card(c)).toBeNull();
    const btn = c.querySelector("[data-error-toggle]") as HTMLElement;
    expect(btn.getAttribute("aria-expanded")).toBe("false");
    fireEvent.click(btn);
    expect(btn.getAttribute("aria-expanded")).toBe("true");
    expect(c.querySelector("[data-error-tool]")?.textContent).toBe("glob");
    const msg = c.querySelector('[role="alert"]') as HTMLElement;
    expect(msg.textContent).toBe("bad");
    expect(msg.className).toContain("text-danger");
    fireEvent.click(btn);
    expect(card(c)).toBeNull();
  });
  it("replaces the renderer of a failed edit with a danger header and shows the card after a click", () => {
    const c = mount(tool("a", "edit", "error", { error: "Could not find oldString in x.", input: { path: "src/a.ts" } }));
    expect(card(c)).toBeNull();
    expect(c.querySelector('[data-part="edit"]')).toBeNull();
    const header = c.querySelector("[data-block-header]") as HTMLElement;
    expect(header.className).toContain("text-danger");
    expect(header.textContent).toBe("← Edit src/a.ts");
    fireEvent.click(c.querySelector("[data-error-toggle]")!);
    expect(card(c)).not.toBeNull();
    expect(c.querySelector("[data-error-hint]")?.textContent).toContain("Read the file again");
  });
  it("remembers the expanded state under err:<id> across a remount", () => {
    const memory = createExpansionMemory();
    const part = tool("e1", "glob", "error", { error: "boom", input: { pattern: "*" } });
    const [mounted, setMounted] = createSignal(true);
    const { container } = render(() => (
      <ExpansionContext.Provider value={memory}>
        <Show when={mounted()}>
          <ToolCall part={part} view={describePart(part) as ToolView} />
        </Show>
      </ExpansionContext.Provider>
    ));
    fireEvent.click(container.querySelector("[data-error-toggle]")!);
    expect(memory.get("err:e1")).toBe(true);
    setMounted(false);
    setMounted(true);
    expect(card(container)).not.toBeNull();
    fireEvent.click(container.querySelector("[data-error-toggle]")!);
    expect(memory.get("err:e1")).toBe(false);
  });
  it("is not clickable for a denied tool or a failure with no error text", () => {
    const denied = mount(tool("a", "glob", "error", { error: "The user rejected permission to use this specific tool call.", input: { pattern: "*" } }));
    expect(denied.querySelector("[data-error-toggle]")).toBeNull();
    expect(card(denied)).toBeNull();
    for (const error of [undefined, "", "   "]) {
      const c = mount(tool("b", "glob", "error", { ...(error === undefined ? {} : { error }), input: { pattern: "*" } }));
      expect(c.querySelector("[data-inline-row]")?.className).toContain("text-danger");
      expect(c.querySelector("[data-error-toggle]")).toBeNull();
      expect(card(c)).toBeNull();
    }
  });
  it("shows a failed child of a collapsed group as a collapsed danger row that expands on a click", () => {
    const parts = [tool("a", "read", "completed"), tool("b", "glob", "error", { error: "x", input: { pattern: "*" } })];
    const { container } = render(() => <ToolGroup parts={parts} />);
    expect(container.querySelector("button")?.getAttribute("aria-expanded")).toBe("false");
    expect(card(container)).toBeNull();
    const toggle = container.querySelector("[data-error-toggle]") as HTMLElement;
    expect(toggle.closest('[aria-hidden="true"]')).toBeNull();
    fireEvent.click(toggle);
    expect(container.querySelectorAll('[data-part="tool-error"]').length).toBe(1);
  });
});
