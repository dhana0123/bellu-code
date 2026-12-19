import { MemoryRouter, Route } from "@solidjs/router";
import { cleanup, fireEvent, render, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { Composer } from "./composer";

afterEach(cleanup);

function setup() {
  const prompt = vi.fn(async () => ({}));
  const command = vi.fn(async () => ({}));
  const skill = vi.fn(async () => ({}));
  const client = {
    subscribe: () => () => {},
    agent: { list: async () => ({ data: [{ name: "reviewer", builtin: false, hidden: false, mode: "subagent" }] }) },
    model: { list: async () => ({ data: [] }), default: async () => ({ provider_id: "p", model_id: "m", name: "M", source: "fallback" }) },
    provider: { list: async () => ({ data: [] }) },
    command: {
      list: async () => ({
        data: [
          { name: "review", source: "builtin" },
          { name: "deploy", source: "skill" },
        ],
      }),
    },
    fs: { find: async () => ({ paths: [] }) },
    mcp: { resource: { list: async () => ({ data: [], errors: {} }) } },
    session: {
      list: async () => ({ data: [{ id: "ses_9", title: "Fix login", agent: "build" }] }),
      prompt,
      command,
      skill,
      interrupt: vi.fn(async () => ({})),
    },
  } as unknown as BelluClient;
  const view = render(() => (
    <AppEventsProvider client={client}>
      <MemoryRouter>
        <Route path="/" component={() => <Composer sessionId="s1" busy={false} />} />
      </MemoryRouter>
    </AppEventsProvider>
  ));
  return { view, prompt, command, skill };
}

function type(box: HTMLTextAreaElement, value: string) {
  box.value = value;
  box.setSelectionRange(value.length, value.length);
  fireEvent.input(box);
}

describe("Composer mentions and slash commands", () => {
  it("adds a Session line with title and id when a session mention is sent", async () => {
    const { view, prompt } = setup();
    const box = view.getByLabelText("Prompt") as HTMLTextAreaElement;
    type(box, "see @");
    await waitFor(() => expect(view.getByRole("option", { name: /Fix login/ })).toBeTruthy());
    fireEvent.click(view.getByRole("option", { name: /Fix login/ }));
    await waitFor(() => expect(box.value).toBe("see @Fix login "));
    fireEvent.keyDown(box, { key: "Enter" });
    await waitFor(() => expect(prompt).toHaveBeenCalled());
    expect((prompt.mock.calls[0] as unknown[])[1]).toMatchObject({ text: "see @Fix login\nSession: Fix login (ses_9)" });
  });

  it("routes a leading /command to session.command", async () => {
    const { view, prompt, command } = setup();
    const box = view.getByLabelText("Prompt") as HTMLTextAreaElement;
    type(box, "/review src/a.go");
    fireEvent.keyDown(box, { key: "Enter" });
    await waitFor(() => expect(command).toHaveBeenCalled());
    expect((command.mock.calls[0] as unknown[])[1]).toMatchObject({ name: "review", arguments: "src/a.go" });
    expect(prompt).not.toHaveBeenCalled();
  });

  it("routes a skill command to session.skill", async () => {
    const { view, skill } = setup();
    const box = view.getByLabelText("Prompt") as HTMLTextAreaElement;
    type(box, "/deploy now");
    fireEvent.keyDown(box, { key: "Enter" });
    await waitFor(() => expect(skill).toHaveBeenCalled());
    expect((skill.mock.calls[0] as unknown[])[1]).toMatchObject({ name: "deploy", arguments: "now" });
  });
});
