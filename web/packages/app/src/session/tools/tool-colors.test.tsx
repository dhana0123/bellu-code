import type { Part } from "@bellucode/client";
import { fireEvent, render } from "@solidjs/testing-library";
import { describe, expect, it } from "vitest";
import { describePart } from "../parts";
import { ToolCall } from "./tool-call";
import type { ToolView } from "./types";
const tool = (name: string, status: string, extra: Record<string, unknown> = {}): Part => ({
  id: "a", message_id: "m", ordinal: 0, type: "tool", data: { tool: name, status, input: {}, ...extra }, session_id: "s", time_created: 1, time_updated: 1,
});
const mount = (part: Part) => render(() => <ToolCall part={part} view={describePart(part) as ToolView} />).container;
const label = (c: HTMLElement) => c.querySelector("[data-inline-label]") as HTMLElement;
const row = (c: HTMLElement) => c.querySelector("[data-inline-row]") as HTMLElement;
describe("tool color roles", () => {
  it("uses the warning token while awaiting permission", () => {
    const c = mount(tool("glob", "awaiting_permission", { input: { pattern: "*.ts" } }));
    expect(row(c).className).toContain("text-warning");
    expect(row(c).getAttribute("data-tone")).toBe("warning");
  });
  it("uses the danger token and no error card for a failed tool until it is clicked", () => {
    const c = mount(tool("glob", "error", { input: { pattern: "*.ts" }, error: "boom" }));
    expect(row(c).className).toContain("text-danger");
    expect(c.querySelector('[data-part="tool-error"]')).toBeNull();
    fireEvent.click(c.querySelector("[data-error-toggle]")!);
    expect(c.querySelector('[data-part="tool-error"]')).not.toBeNull();
    fireEvent.click(c.querySelector("[data-error-toggle]")!);
    expect(c.querySelector('[data-part="tool-error"]')).toBeNull();
  });
  it("uses danger and no toggle for a failed tool with no error text", () => {
    const c = mount(tool("glob", "error", { input: { pattern: "*.ts" } }));
    expect(row(c).className).toContain("text-danger");
    expect(c.querySelector("[data-error-toggle]")).toBeNull();
  });
  it("uses muted line-through, no danger and no error card for a denied tool", () => {
    const c = mount(tool("glob", "error", { input: { pattern: "*.ts" }, error: "The user rejected permission to use this specific tool call." }));
    expect(row(c).className).toContain("text-muted-foreground");
    expect(row(c).className).not.toContain("text-danger");
    expect(label(c).className).toContain("line-through");
    expect(c.querySelector('[data-part="tool-error"]')).toBeNull();
  });
  it("uses muted-foreground for a completed row, and the icon stays aria-hidden", () => {
    const c = mount(tool("read", "completed", { input: { filePath: "a.ts" } }));
    expect(row(c).className).toContain("text-muted-foreground");
    expect(c.querySelector("[data-inline-icon]")?.getAttribute("aria-hidden")).toBe("true");
  });
  it("shows pending text with a spinner while the main argument is missing", () => {
    const c = mount(tool("read", "running", { input: {} }));
    expect(label(c).textContent).toBe("Reading file…");
    expect(c.querySelector("[data-inline-spinner]")).not.toBeNull();
  });
  it("labels a generic tool with its primitive input fields", () => {
    const c = mount(tool("mystery", "completed", { input: { a: 1, b: "x" } }));
    expect(label(c).textContent).toBe("mystery [a=1, b=x]");
  });
  it("shows write, edit and patch headers", () => {
    const w = mount(tool("write", "completed", { input: { path: "a.ts", content: "x\ny" } }));
    expect(w.querySelector("[data-diff-header]")?.textContent).toContain("# Wrote a.ts");
    const e = mount(tool("edit", "completed", { input: { path: "a.ts", oldString: "a", newString: "b" } }));
    expect(e.querySelector("[data-diff-header]")?.textContent).toContain("← Edit a.ts");
    const p = mount(tool("edit", "running", { input: {} }));
    expect(p.querySelector("[data-block-header]")?.textContent).toBe("Preparing edit…");
    const failed = mount(tool("edit", "error", { input: { path: "a.ts" }, error: "x" }));
    expect(failed.querySelector("[data-block-header]")?.textContent).toBe("← Edit a.ts");
    expect(failed.querySelector("[data-block-header]")?.className).toContain("text-danger");
  });
});
