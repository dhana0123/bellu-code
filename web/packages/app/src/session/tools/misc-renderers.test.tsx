import type { Part } from "@bellucode/client";
import { fireEvent, render } from "@solidjs/testing-library";
import { describe, expect, it } from "vitest";
import { describePart } from "../parts";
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
    expect(c.querySelector("[data-fetch-target]")?.textContent).toBe("https://x.dev");
    expect(c.querySelector("[data-tool-output]")?.textContent?.length).toBe(OUTPUT_CAP);
    fireEvent.click(c.querySelector("[data-fetch-expand]")!);
    expect(c.querySelector("[data-tool-output]")?.textContent?.length).toBe(OUTPUT_CAP + 10);
  });
  it("shows the websearch query", () => {
    expect(mount("websearch", { query: "solid js" }, "r").querySelector("[data-fetch-target]")?.textContent).toBe("solid js");
  });
  it("falls back to Generic on malformed input", () => {
    const c = mount("webfetch", "nope{");
    expect(c.querySelector("[data-fetch-target]")).toBeNull();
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
    expect(mount("skill", { name: "deploy" }, "text").querySelector("[data-skill-name]")?.textContent).toBe("deploy");
  });
  it("falls back to Generic on malformed input", () => {
    const c = mount("skill", "{bad");
    expect(c.querySelector("[data-skill-name]")).toBeNull();
    expect(c.querySelector('[data-part="tool"]')).not.toBeNull();
  });
});
describe("question renderer", () => {
  it("shows each question with its answer", () => {
    const c = mount("question", { questions: [{ text: "Which?" }, { text: "Why?" }] }, "", { answers: [["A", "B"], []] });
    expect(c.querySelectorAll("[data-question-text]")[0]?.textContent).toBe("Which?");
    const a = c.querySelectorAll("[data-question-answer]");
    expect(a[0]?.textContent).toBe("A, B");
    expect(a[1]?.textContent).toBe("Unanswered");
  });
  it("falls back to Generic on malformed input", () => {
    const c = mount("question", { questions: "x" });
    expect(c.querySelector("[data-question-item]")).toBeNull();
    expect(c.querySelector('[data-part="tool"]')).not.toBeNull();
  });
});
describe("todo renderer", () => {
  it("marks each status distinctly, not by colour alone", () => {
    const todos = [
      { content: "one", status: "completed" },
      { content: "two", status: "in_progress" },
      { content: "three", status: "pending" },
    ];
    const c = mount("todo", { todos }, "", { todos });
    const marks = [...c.querySelectorAll("[data-todo-mark]")].map((e) => e.textContent);
    expect(new Set(marks).size).toBe(3);
    expect(c.querySelectorAll("[data-todo-item]")[1]?.textContent).toContain("in progress");
    expect(c.querySelector("[data-todo-count]")?.textContent?.replace(/\s/g, "")).toBe("1/3");
  });
  it("falls back to Generic on malformed input", () => {
    const c = mount("todo", "bad{");
    expect(c.querySelector("[data-todo-item]")).toBeNull();
    expect(c.querySelector('[data-part="tool"]')).not.toBeNull();
  });
});
