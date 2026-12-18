import type { Part } from "@bellucode/client";
import { render } from "@solidjs/testing-library";
import { describe, expect, it } from "vitest";
import { ToolCall } from "./tool-call";
import { ToolGroup } from "./tool-group";
import { describePart } from "../parts";
import type { ToolView } from "./types";
const tool = (id: string, name: string, status: string, extra: Record<string, unknown> = {}): Part => ({
  id, message_id: "m", ordinal: 0, type: "tool", data: { tool: name, status, input: {}, ...extra }, session_id: "s", time_created: 1, time_updated: 1,
});
describe("tool error card", () => {
  it("renders title, message, tool name and hint with role=alert, expanded", () => {
    const part = tool("a", "shell", "error", { error: "bad", metadata: { exit: 1 } });
    const { container } = render(() => <ToolCall part={part} view={describePart(part) as ToolView} />);
    expect(container.querySelector("[data-error-title]")?.textContent).toBe("Command failed (exit 1)");
    expect(container.querySelector("[data-error-tool]")?.textContent).toBe("shell");
    const msg = container.querySelector('[role="alert"]') as HTMLElement;
    expect(msg.textContent).toBe("bad");
    expect(msg.className).toContain("text-danger");
    expect(container.querySelector("[aria-expanded]")).toBeNull();
  });
  it("replaces the renderer of a failed edit", () => {
    const part = tool("a", "edit", "error", { error: "Could not find oldString in x." });
    const { container } = render(() => <ToolCall part={part} view={describePart(part) as ToolView} />);
    expect(container.querySelector('[data-part="tool-error"]')).not.toBeNull();
    expect(container.querySelector('[data-part="edit"], [data-part="tool"]')).toBeNull();
    expect(container.querySelector("[data-error-hint]")?.textContent).toContain("Read the file again");
  });
  it("shows a failed child below a collapsed group's summary row", () => {
    const parts = [tool("a", "read", "completed"), tool("b", "shell", "error", { error: "x", metadata: { exit: 3 } })];
    const { container } = render(() => <ToolGroup parts={parts} />);
    expect(container.querySelector("button")?.getAttribute("aria-expanded")).toBe("false");
    const card = container.querySelector('[data-part="tool-error"]') as HTMLElement;
    expect(card).not.toBeNull();
    expect(card.closest('[aria-hidden="true"]')).toBeNull();
    expect(container.querySelectorAll('[data-part="tool-error"]').length).toBe(1);
  });
});
