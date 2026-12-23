import { Route, Router } from "@solidjs/router";
import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import type { ProjectInfo } from "@bellucode/client";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../src/events/provider";
import { Home } from "../src/home/home";
import { ShellDataProvider } from "../src/shell/shell-data";

window.scrollTo = (() => {}) as typeof window.scrollTo;

afterEach(() => {
  cleanup();
  localStorage.clear();
});

const proj = (id: string, name: string, over: Partial<ProjectInfo> = {}): ProjectInfo =>
  ({ id, name, root: `/work/${id}`, color: "", current: false, git: false, last_used: 0, time_created: 1, missing: false, ...over }) as ProjectInfo;

function mount(over: { worktreeCreate?: () => Promise<unknown> } = {}) {
  const create = vi.fn(async () => ({ id: "ses_new" }));
  const prompt = vi.fn(async () => ({}));
  const worktreeCreate = vi.fn<(...args: unknown[]) => Promise<unknown>>(async () => over.worktreeCreate?.() ?? {});
  const client = {
    subscribe: () => () => {},
    session: { create, prompt, list: async () => ({ data: [] }) },
    project: { list: async () => ({ data: [proj("prj_a", "Alpha", { current: true, git: true }), proj("prj_b", "Beta")] }) },
    worktree: { list: async () => ({ data: [] }), create: worktreeCreate },
    model: {
      default: async () => ({ provider_id: "a", model_id: "m1", name: "Model One", source: "fallback" }),
      list: async () => ({ data: [{ provider_id: "a", model_id: "m1", name: "Model One" }] }),
    },
    provider: { list: async () => ({ data: [{ id: "a", name: "A", has_credentials: true, usable: true }] }) },
    agent: { list: async () => ({ data: [] }) },
  } as unknown as BelluClient;
  window.history.pushState({}, "", "/");
  render(() => (
    <AppEventsProvider client={client}>
      <ShellDataProvider>
        <Router>
          <Route path="/" component={Home} />
          <Route path="/session/:id" component={() => <p data-opened>session open</p>} />
        </Router>
      </ShellDataProvider>
    </AppEventsProvider>
  ));
  return { create, prompt, worktreeCreate };
}
const chip = () => document.querySelector("[data-slot='location-chip']") as HTMLElement;
const send = async (text: string) => {
  await waitFor(() => expect(screen.getByText("Default · Model One")).toBeTruthy());
  const box = screen.getByLabelText("Prompt") as HTMLTextAreaElement;
  fireEvent.input(box, { target: { value: text } });
  fireEvent.keyDown(box, { key: "Enter" });
  return box;
};

describe("Home with the location picker", () => {
  it("starts the session in the project picked from Other projects", async () => {
    const { create, prompt } = mount();
    await waitFor(() => expect(chip().textContent).toContain("Alpha"));
    fireEvent.click(chip());
    fireEvent.click(await screen.findByText("Other projects"));
    fireEvent.click(await screen.findByText("Beta"));
    await waitFor(() => expect(chip().textContent).toContain("Beta"));
    expect(JSON.parse(localStorage.getItem("bellu.projects.selection")!).projectId).toBe("prj_b");
    expect(JSON.parse(localStorage.getItem("bellu.projects.used")!)).toContain("prj_b");
    await send("hello");
    await waitFor(() => expect(document.querySelector("[data-opened]")).toBeTruthy());
    expect(create).toHaveBeenCalledWith({ project_id: "prj_b" });
    expect(prompt).toHaveBeenCalledWith("ses_new", { agent: "build", text: "hello" });
  });

  it("creates a worktree for the selected new worktree before the prompt", async () => {
    localStorage.setItem(
      "bellu.projects.selection",
      JSON.stringify({ location: "local", projectId: "prj_a", target: { kind: "new-worktree" } }),
    );
    const { worktreeCreate, prompt } = mount();
    await send("go");
    await waitFor(() => expect(prompt).toHaveBeenCalled());
    expect(worktreeCreate).toHaveBeenCalledWith({ branch: "bellu/sesnew", session_id: "ses_new", project_id: "prj_a" });
  });

  it("opens the session without sending the prompt when the worktree step fails", async () => {
    localStorage.setItem(
      "bellu.projects.selection",
      JSON.stringify({ location: "local", projectId: "prj_a", target: { kind: "new-worktree" } }),
    );
    const { prompt } = mount({ worktreeCreate: () => Promise.reject(new Error("worktree broke")) });
    await send("keep me");
    await waitFor(() => expect(document.querySelector("[data-opened]")).toBeTruthy());
    expect(prompt).not.toHaveBeenCalled();
  });
});
