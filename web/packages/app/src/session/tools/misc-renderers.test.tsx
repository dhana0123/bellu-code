import type { Part } from "@bellucode/client";
import { fireEvent, render } from "@solidjs/testing-library";
import { describe, expect, it } from "vitest";
import { describePart } from "../parts";
import { ToolCall } from "./tool-call";
import { OUTPUT_CAP } from "./fetch-renderer";
import { rendererFor } from "./registry";
import type { ToolView } from "./types";
function mount(tool: string, input: unknown, output = "", metadata?: Record<string, unknown>, status = "completed") {
  const part: Part = {
    id: "t", message_id: "m", ordinal: 0, type: "tool", session_id: "s", time_created: 1000, time_updated: 2000,
    data: { tool, status, input, output, ...(metadata ? { metadata } : {}) },
  };
  const view = describePart(part) as ToolView;
  const R = rendererFor(tool);
  return render(() => <R part={part} view={view} sessionId="s" />).container;
}
describe("fetch renderer", () => {
  it("shows url, caps output at 4000 chars and expands", () => {
    const c = mount("webfetch", { url: "https://x.dev" }, "a".repeat(OUTPUT_CAP + 10));
    expect(c.querySelector("[data-inline-label]")?.textContent).toBe("WebFetch https://x.dev");
    expect(c.querySelector("[data-tool-output]")?.textContent?.length).toBe(OUTPUT_CAP);
    fireEvent.click(c.querySelector("[data-fetch-expand]")!);
    expect(c.querySelector("[data-tool-output]")?.textContent?.length).toBe(OUTPUT_CAP + 10);
  });
  it("shows the websearch query", () => {
    expect(mount("websearch", { query: "solid js" }, "r").querySelector("[data-inline-label]")?.textContent).toBe('Web Search "solid js"');
  });
  it("falls back to Generic on malformed input", () => {
    const c = mount("webfetch", "nope{");
    expect(c.querySelector("[data-inline-label]")?.textContent).not.toContain("WebFetch");
    expect(c.querySelector('[data-part="tool"]')).not.toBeNull();
  });
});
describe("action result renderer", () => {
  it("shows action and result summary", () => {
    const c = mount("worktree", { action: "create", branch: "b" }, "Created worktree\nmore");
    expect(c.querySelector("[data-action]")?.textContent).toBe("create");
    expect(c.querySelector("[data-action-summary]")?.textContent).toBe("Created worktree");
  });
  it("falls back to Generic on malformed input", () => {
    const c = mount("schedule", { nope: 1 });
    expect(c.querySelector("[data-action]")).toBeNull();
    expect(c.querySelector('[data-part="tool"]')).not.toBeNull();
  });
});
describe("skill renderer", () => {
  it("shows the skill name", () => {
    expect(mount("skill", { name: "deploy" }, "text").querySelector("[data-inline-label]")?.textContent).toBe('Skill "deploy"');
  });
  it("falls back to Generic on malformed input", () => {
    const c = mount("skill", "{bad");
    expect(c.querySelector("[data-inline-label]")?.textContent).not.toContain("Skill");
    expect(c.querySelector('[data-part="tool"]')).not.toBeNull();
  });
});
describe("question renderer", () => {
  it("shows a # Questions block with each question muted and its answer", () => {
    const c = mount("question", { questions: [{ text: "Which?" }, { text: "Why?" }] }, "", { answers: [["A", "B"], []] });
    expect(c.querySelector("[data-block-header]")?.textContent).toBe("# Questions");
    const q = c.querySelectorAll("[data-question-text]");
    expect(q[0]?.textContent).toBe("Which?");
    expect(q[0]?.className).toContain("text-muted-foreground");
    const a = c.querySelectorAll("[data-question-answer]");
    expect(a[0]?.textContent).toBe("A, B");
    expect(a[0]?.className).toContain("text-foreground");
    expect(a[1]?.textContent).toBe("(no answer)");
  });
  it("shows one inline row while the questions are unanswered", () => {
    const c = mount("question", { questions: [{ text: "Which?" }] }, "", undefined, "running");
    expect(c.querySelector("[data-question-item]")).toBeNull();
    expect(c.querySelector("[data-inline-label]")?.textContent).toBe("Asked 1 question");
  });
  it("falls back to a single row on malformed input", () => {
    const c = mount("question", { questions: "x" });
    expect(c.querySelector("[data-question-item]")).toBeNull();
    expect(c.querySelector('[data-part="tool"]')).not.toBeNull();
  });
});
describe("todo renderer", () => {
  it("shows a # Todos block with the OpenCode markers", () => {
    const todos = [
      { content: "one", status: "completed" },
      { content: "two", status: "in_progress" },
      { content: "three", status: "pending" },
      { content: "four", status: "cancelled" },
    ];
    const c = mount("todo", { todos }, "", { todos });
    expect(c.querySelector("[data-block-header]")?.textContent).toBe("# Todos");
    const marks = [...c.querySelectorAll("[data-todo-mark]")].map((e) => e.textContent);
    expect(marks).toEqual(["[✓]", "[•]", "[ ]", "[-]"]);
    const items = c.querySelectorAll("[data-todo-item]");
    expect(items[1]?.className).toContain("text-warning");
    expect(items[0]?.className).toContain("text-muted-foreground");
    expect(items[3]?.className).toContain("line-through");
  });
  it("shows one inline row before the todos complete", () => {
    const c = mount("todo", { todos: [] }, "", undefined, "running");
    expect(c.querySelector("[data-todo-item]")).toBeNull();
    expect(c.querySelector("[data-inline-label]")?.textContent).toBe("Updating todos…");
  });
  it("falls back to a single row on malformed input", () => {
    const c = mount("todo", "bad{");
    expect(c.querySelector("[data-todo-item]")).toBeNull();
    expect(c.querySelector('[data-part="tool"]')).not.toBeNull();
  });
});
describe("failed tools in the misc renderers", () => {
  it.each([["webfetch", { url: "https://x.dev" }], ["worktree", { action: "create" }]])("shows %s as a danger row with the error after a click", (tool, input) => {
    const part: Part = {
      id: "t", message_id: "m", ordinal: 0, type: "tool", session_id: "s", time_created: 1, time_updated: 2,
      data: { tool, status: "error", input, error: "boom" },
    };
    const c = render(() => <ToolCall part={part} view={describePart(part) as ToolView} />).container;
    expect(c.querySelector("[data-inline-row]")?.className).toContain("text-danger");
    expect(c.querySelector('[data-part="tool-error"]')).toBeNull();
    fireEvent.click(c.querySelector("[data-error-toggle]")!);
    expect(c.querySelector('[data-part="tool-error"]')).not.toBeNull();
  });
});
