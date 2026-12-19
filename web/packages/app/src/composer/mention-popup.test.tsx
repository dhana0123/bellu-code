import { cleanup, fireEvent, render, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it } from "vitest";
import fc from "fast-check";
import { activeMention, insertMention, moveActive, type MentionTarget } from "./logic/mention";
import { commandOptions } from "./mention-popup";
import { PromptComposer } from "./prompt-composer";
import type { Suggest } from "./suggest";

afterEach(cleanup);

const targets: MentionTarget[] = [
  { kind: "session", label: "Fix login", value: "ses_1" },
  { kind: "agent", label: "reviewer", value: "reviewer" },
  { kind: "resource", label: "Schema", value: "file:///schema", server: "db" },
];

function fake(over: Partial<Suggest> & { errors?: string[] } = {}): Suggest {
  return {
    mentions: async () => ({ targets, errors: over.errors ?? [] }),
    commands: async () => ({
      commands: [
        { name: "review", source: "builtin", hint: "[file]" },
        { name: "deploy", source: "skill" },
      ],
      errors: [],
    }),
    ...over,
  };
}

describe("mention popup", () => {
  it("renders grouped sections with option roles and wires aria-activedescendant", async () => {
    const view = render(() => <PromptComposer suggest={fake()} />);
    const box = view.getByLabelText("Prompt") as HTMLTextAreaElement;
    box.value = "@";
    box.setSelectionRange(1, 1);
    fireEvent.input(box);
    await waitFor(() => expect(view.getAllByRole("option").length).toBe(3));
    expect(view.getByRole("listbox")).toBeTruthy();
    expect(["Sessions", "Agents", "db"].every((g) => view.getByRole("group", { name: g }))).toBe(true);
    const first = view.getAllByRole("option")[0];
    expect(first.getAttribute("aria-selected")).toBe("true");
    expect(box.getAttribute("aria-activedescendant")).toBe(first.id);
    fireEvent.keyDown(box, { key: "ArrowUp" });
    expect(view.getAllByRole("option")[2].getAttribute("aria-selected")).toBe("true");
  });

  it("groups / rows as commands, skills, plugins and MCP servers", () => {
    const rows = commandOptions(
      [
        { name: "srv:summarize", source: "mcp" },
        { name: "figma", source: "skill", plugin: "design" },
        { name: "deploy", source: "skill", description: "Ship it" },
        { name: "review", source: "builtin", hint: "[file]" },
      ],
      "",
    );
    expect(rows.map((r) => [r.group, r.label, r.icon])).toEqual([
      ["Commands", "review", "command"],
      ["Skills", "deploy", "skill"],
      ["Plugin · design", "figma", "plugin"],
      ["MCP · srv", "srv:summarize", "mcp"],
    ]);
    expect(rows[1]?.hint).toBe("Ship it");
    expect(rows[0]?.badge).toBe("[file]");
  });

  it("inserts the active option with Enter and shows command groups and hint for /", async () => {
    const view = render(() => <PromptComposer suggest={fake()} />);
    const box = view.getByLabelText("Prompt") as HTMLTextAreaElement;
    box.value = "/";
    box.setSelectionRange(1, 1);
    fireEvent.input(box);
    await waitFor(() => expect(view.getAllByRole("option").length).toBe(2));
    expect(view.getByRole("group", { name: "Commands" })).toBeTruthy();
    expect(view.getByRole("group", { name: "Skills" })).toBeTruthy();
    expect(view.getByText("[file]")).toBeTruthy();
    fireEvent.keyDown(box, { key: "ArrowDown" });
    fireEvent.keyDown(box, { key: "Enter" });
    await waitFor(() => expect(box.value).toBe("/deploy "));
    expect(view.queryByRole("listbox")).toBeNull();
  });

  it("closes on Escape and keeps the text", async () => {
    const view = render(() => <PromptComposer suggest={fake()} />);
    const box = view.getByLabelText("Prompt") as HTMLTextAreaElement;
    box.value = "hi @rev";
    box.setSelectionRange(7, 7);
    fireEvent.input(box);
    await waitFor(() => expect(view.getAllByRole("option").length).toBe(3));
    fireEvent.keyDown(box, { key: "Escape" });
    await waitFor(() => expect(view.queryByRole("listbox")).toBeNull());
    expect(box.value).toBe("hi @rev");
  });

  it("shows a text error for a failing source and keeps the other groups", async () => {
    const view = render(() => (
      <PromptComposer suggest={fake({ errors: ["Could not load sessions: boom"] })} />
    ));
    const box = view.getByLabelText("Prompt") as HTMLTextAreaElement;
    box.value = "@";
    box.setSelectionRange(1, 1);
    fireEvent.input(box);
    await waitFor(() => expect(view.getByText("Could not load sessions: boom")).toBeTruthy());
    expect(view.getAllByRole("option").length).toBe(3);
  });
});

describe("Property 41: popup navigation wraps and selection inserts a well-formed mention", () => {
  // **Validates: Requirements 22.5**
  it("moves modulo the list length and leaves no active mention after insertion", () => {
    fc.assert(
      fc.property(
        fc.integer({ min: 1, max: 12 }),
        fc.array(fc.constantFrom("up", "down"), { maxLength: 30 }),
        fc.stringMatching(/^[a-z ]{0,10}$/),
        fc.stringMatching(/^[a-z]{1,8}$/),
        fc.stringMatching(/^[a-z]{0,5}$/),
        (count, presses, prefix, label, query) => {
          let index = 0;
          for (const dir of presses) {
            const next = moveActive(index, count, dir as "up" | "down");
            expect(next).toBe((index + (dir === "down" ? 1 : -1) + count) % count);
            index = next;
          }
          const text = `${prefix} @${query}`;
          const start = prefix.length + 1;
          const m = activeMention(text, text.length);
          expect(m?.start).toBe(start);
          const out = insertMention(text, start, text.length, { kind: "agent", label, value: label });
          expect(out.text).toBe(`${prefix} @${label} `);
          expect(activeMention(out.text, out.caret)).toBeNull();
        },
      ),
    );
  });
});
