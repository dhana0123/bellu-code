import { RequestError } from "@bellucode/client";
import { MemoryRouter, Route } from "@solidjs/router";
import { fireEvent, render, waitFor } from "@solidjs/testing-library";
import { describe, expect, it, vi, beforeEach } from "vitest";
import { createSignal } from "solid-js";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { Composer, defaultModelLabel, groupModels, pickableAgents } from "./composer";

const agent = (name: string, over = {}) => ({ name, builtin: false, hidden: false, mode: "primary", ...over });

describe("composer helpers", () => {
  it("lists build and plan first and hides subagents", () => {
    const out = pickableAgents([agent("zed"), agent("plan"), agent("sub", { mode: "subagent" }), agent("build"), agent("h", { hidden: true })]);
    expect(out.map((a) => a.name)).toEqual(["build", "plan", "zed"]);
  });
  it("groups models by provider and drops providers without credentials", () => {
    const m = (provider_id: string, model_id: string) => ({ provider_id, model_id, name: model_id }) as never;
    const groups = groupModels([m("a", "x"), m("b", "y")], [
      { id: "a", name: "A", has_credentials: true, usable: true },
      { id: "b", name: "B", has_credentials: false, usable: false },
    ]);
    expect(groups.map((g) => g.provider.id)).toEqual(["a"]);
  });
  it("labels the default model", () => {
    expect(defaultModelLabel({ provider_id: "p", model_id: "m", name: "Model M", source: "fallback" })).toBe("Default · Model M");
    expect(defaultModelLabel(undefined)).toBe("Default model");
  });
});

type DefaultAnswer = { provider_id: string; model_id: string; name: string; source: string } | "none";

function setup(prompt: ReturnType<typeof vi.fn>, busy = false, fallback: DefaultAnswer = { provider_id: "fake", model_id: "m", name: "Fake M", source: "fallback" }) {
  const client = {
    subscribe: () => () => {},
    agent: { list: async () => ({ data: [] }) },
    model: {
      list: async () => ({ data: [] }),
      default: async () => {
        if (fallback === "none") {
          throw new RequestError("not_found", "model.default", 404, { error: { code: "not_found", message: "none", retryable: false } } as never);
        }
        return fallback;
      },
    },
    provider: { list: async () => ({ data: [] }) },
    session: { prompt, interrupt: vi.fn(async () => ({})) },
  } as unknown as BelluClient;
  const view = render(() => (
    <AppEventsProvider client={client}>
      <MemoryRouter>
        <Route path="/" component={() => <Composer sessionId="s1" busy={busy} />} />
      </MemoryRouter>
    </AppEventsProvider>
  ));
  return { view, client };
}
describe("Composer", () => {
  // Drafts saved by earlier tests would put text in the box (session s1).
  beforeEach(() => localStorage.clear());
  it("submits on Enter, but Shift+Enter does not submit", async () => {
    const prompt = vi.fn(async () => ({}));
    const { view } = setup(prompt);
    const box = view.getByLabelText("Prompt") as HTMLTextAreaElement;
    fireEvent.input(box, { target: { value: "hello" } });
    fireEvent.keyDown(box, { key: "Enter", shiftKey: true });
    expect(prompt).not.toHaveBeenCalled();
    fireEvent.keyDown(box, { key: "Enter" });
    await waitFor(() => expect(prompt).toHaveBeenCalledWith("s1", { agent: "build", text: "hello" }));
    await waitFor(() => expect(box.value).toBe(""));
  });
  it("keeps the text and shows an alert when submit fails", async () => {
    const { view } = setup(vi.fn(async () => Promise.reject(new Error("boom"))));
    const box = view.getByLabelText("Prompt") as HTMLTextAreaElement;
    fireEvent.input(box, { target: { value: "keep me" } });
    fireEvent.keyDown(box, { key: "Enter" });
    await waitFor(() => expect(view.getByRole("alert")).toBeTruthy());
    expect(box.value).toBe("keep me");
  });
  it("shows the default model on the model chip", async () => {
    const { view } = setup(vi.fn(async () => ({})));
    await waitFor(() => expect(view.container.querySelector("[data-model-chip]")?.textContent).toContain("Default · Fake M"));
  });
  it("links to provider settings and disables Send when no model is usable", async () => {
    const prompt = vi.fn(async () => ({}));
    const { view } = setup(prompt, false, "none");
    await waitFor(() => expect(view.container.querySelector("[data-add-provider-key]")?.getAttribute("href")).toBe("/settings/providers"));
    const box = view.getByLabelText("Prompt") as HTMLTextAreaElement;
    fireEvent.input(box, { target: { value: "hello" } });
    expect((view.getByLabelText("Send") as HTMLButtonElement).disabled).toBe(true);
    fireEvent.keyDown(box, { key: "Enter" });
    await new Promise((r) => setTimeout(r, 20));
    expect(prompt).not.toHaveBeenCalled();
    expect(box.value).toBe("hello");
  });
  it("grows with lines and shows Stop while busy, with Send once there is text", async () => {
    const { view } = setup(vi.fn(), true);
    await waitFor(() => expect(view.getByLabelText("Prompt")).toBeTruthy());
    expect(view.getByLabelText("Stop")).toBeTruthy();
    expect(view.queryByLabelText("Send")).toBeNull();
    const box = view.getByLabelText("Prompt") as HTMLTextAreaElement;
    fireEvent.input(box, { target: { value: "a\nb\nc" } });
    expect(box.rows).toBe(3);
    expect(view.getByLabelText("Stop")).toBeTruthy();
    expect(view.getByLabelText("Send")).toBeTruthy();
  });
  it("while busy, Enter steers (no delivery) and Mod+Enter queues", async () => {
    const prompt = vi.fn(async () => ({}));
    const { view } = setup(prompt, true);
    await waitFor(() => expect(view.container.querySelector("[data-model-chip]")?.textContent).toContain("Fake M"));
    const box = view.getByLabelText("Prompt") as HTMLTextAreaElement;
    fireEvent.input(box, { target: { value: "steer me" } });
    fireEvent.keyDown(box, { key: "Enter" });
    await waitFor(() => expect(prompt).toHaveBeenCalledWith("s1", { agent: "build", text: "steer me" }));
    await waitFor(() => expect(box.value).toBe(""));
    fireEvent.input(box, { target: { value: "later" } });
    fireEvent.keyDown(box, { key: "Enter", ctrlKey: true });
    await waitFor(() => expect(prompt).toHaveBeenCalledWith("s1", { agent: "build", text: "later", delivery: "queue" }));
  });
  it("the mode toggle makes Enter queue while busy", async () => {
    const prompt = vi.fn(async () => ({}));
    const { view } = setup(prompt, true);
    const toggle = await waitFor(() => view.container.querySelector("[data-delivery-toggle]") as HTMLButtonElement);
    expect(toggle.getAttribute("data-delivery-toggle")).toBe("steer");
    fireEvent.click(toggle);
    expect(toggle.getAttribute("data-delivery-toggle")).toBe("queue");
    const box = view.getByLabelText("Prompt") as HTMLTextAreaElement;
    fireEvent.input(box, { target: { value: "next" } });
    fireEvent.click(view.getByLabelText("Send"));
    await waitFor(() => expect(prompt).toHaveBeenCalledWith("s1", { agent: "build", text: "next", delivery: "queue" }));
  });
  it("hides the mode toggle while idle", async () => {
    const { view } = setup(vi.fn(async () => ({})));
    await waitFor(() => expect(view.getByLabelText("Prompt")).toBeTruthy());
    expect(view.container.querySelector("[data-delivery-toggle]")).toBeNull();
  });
});
describe("Composer quotes", () => {
  function setupQuotes(prompt: ReturnType<typeof vi.fn>) {
    let add: (t: string) => void = () => {};
    const [sid, setSid] = createSignal("s1");
    const client = {
      subscribe: () => () => {},
      agent: { list: async () => ({ data: [] }) },
      model: {
        list: async () => ({ data: [] }),
        default: async () => ({ provider_id: "fake", model_id: "m", name: "Fake M", source: "fallback" }),
      },
      provider: { list: async () => ({ data: [] }) },
      session: { prompt, interrupt: vi.fn(async () => ({})) },
    } as unknown as BelluClient;
    const view = render(() => (
      <AppEventsProvider client={client}>
        <MemoryRouter>
          <Route path="/" component={() => <Composer sessionId={sid()} busy={false} quoteRef={(a) => (add = a)} />} />
        </MemoryRouter>
      </AppEventsProvider>
    ));
    return { view, add: (t: string) => add(t), setSid };
  }
  const chips = (v: { container: HTMLElement }) => Array.from(v.container.querySelectorAll("[data-quote-chip]"));
  it("a sixth quote evicts the oldest", async () => {
    const { view, add } = setupQuotes(vi.fn(async () => ({})));
    for (let i = 1; i <= 6; i++) add(`q${i}`);
    await waitFor(() => expect(chips(view).length).toBe(5));
    expect(chips(view).map((c) => c.getAttribute("title"))).toEqual(["q2", "q3", "q4", "q5", "q6"]);
  });
  it("sends quotes with the typed text and clears them on success", async () => {
    const prompt = vi.fn(async () => ({}));
    const { view, add } = setupQuotes(prompt);
    add("hi");
    await waitFor(() => expect(chips(view).length).toBe(1));
    const box = view.getByLabelText("Prompt") as HTMLTextAreaElement;
    fireEvent.input(box, { target: { value: "answer" } });
    fireEvent.keyDown(box, { key: "Enter" });
    await waitFor(() => expect(prompt).toHaveBeenCalledWith("s1", { agent: "build", text: "> hi\n\nanswer" }));
    await waitFor(() => expect(chips(view).length).toBe(0));
  });
  it("a failed submit keeps the quotes and typed text", async () => {
    const { view, add } = setupQuotes(vi.fn(async () => Promise.reject(new Error("boom"))));
    add("keep");
    await waitFor(() => expect(chips(view).length).toBe(1));
    const box = view.getByLabelText("Prompt") as HTMLTextAreaElement;
    fireEvent.input(box, { target: { value: "typed" } });
    fireEvent.keyDown(box, { key: "Enter" });
    await waitFor(() => expect(view.getByRole("alert")).toBeTruthy());
    expect(chips(view).length).toBe(1);
    expect(box.value).toBe("typed");
  });
  it("removes a quote with the Remove quote control", async () => {
    const { view, add } = setupQuotes(vi.fn(async () => ({})));
    add("a");
    add("b");
    await waitFor(() => expect(chips(view).length).toBe(2));
    fireEvent.click(view.getAllByLabelText("Remove quote")[0]!);
    expect(chips(view).map((c) => c.getAttribute("title"))).toEqual(["b"]);
  });
  it("clears quotes when the session changes", async () => {
    const { view, add, setSid } = setupQuotes(vi.fn(async () => ({})));
    add("x");
    await waitFor(() => expect(chips(view).length).toBe(1));
    setSid("s2");
    await waitFor(() => expect(chips(view).length).toBe(0));
  });
});
describe("Composer quote comments", () => {
  function setupC(prompt: ReturnType<typeof vi.fn>) {
    let add: (t: string) => void = () => {};
    const [sid, setSid] = createSignal("s1");
    const client = {
      subscribe: () => () => {},
      agent: { list: async () => ({ data: [] }) },
      model: {
        list: async () => ({ data: [] }),
        default: async () => ({ provider_id: "fake", model_id: "m", name: "Fake M", source: "fallback" }),
      },
      provider: { list: async () => ({ data: [] }) },
      session: { prompt, interrupt: vi.fn(async () => ({})) },
    } as unknown as BelluClient;
    const view = render(() => (
      <AppEventsProvider client={client}>
        <MemoryRouter>
          <Route path="/" component={() => <Composer sessionId={sid()} busy={false} quoteRef={(a) => (add = a)} />} />
        </MemoryRouter>
      </AppEventsProvider>
    ));
    return { view, add: (t: string) => add(t), setSid };
  }
  const comment = (v: { getByLabelText: (s: string) => HTMLElement }) => v.getByLabelText("Quote comment") as HTMLInputElement;
  it("caps the comment at 500 characters and shows the count", async () => {
    const { view, add } = setupC(vi.fn(async () => ({})));
    add("q");
    await waitFor(() => expect(comment(view)).toBeTruthy());
    fireEvent.input(comment(view), { target: { value: "x".repeat(600) } });
    await waitFor(() => expect(comment(view).value.length).toBe(500));
    expect(view.container.querySelector("[data-quote-comment-count]")?.textContent).toBe("500/500");
  });
  it("keeps the same comment input while typing and does not echo the text below it", async () => {
    const { view, add } = setupC(vi.fn(async () => ({})));
    add("q");
    await waitFor(() => expect(comment(view)).toBeTruthy());
    const input = comment(view);
    input.focus();
    fireEvent.input(input, { target: { value: "abc" } });
    await waitFor(() => expect(comment(view).value).toBe("abc"));
    expect(comment(view)).toBe(input);
    expect(document.activeElement).toBe(input);
    expect(view.container.querySelector("[data-quote-comment-preview]")).toBeNull();
  });
  it("sends the quote and comment, then clears both", async () => {
    const prompt = vi.fn(async () => ({}));
    const { view, add } = setupC(prompt);
    add("hi");
    await waitFor(() => expect(comment(view)).toBeTruthy());
    fireEvent.input(comment(view), { target: { value: "why?" } });
    const box = view.getByLabelText("Prompt") as HTMLTextAreaElement;
    fireEvent.input(box, { target: { value: "answer" } });
    fireEvent.keyDown(box, { key: "Enter" });
    await waitFor(() => expect(prompt).toHaveBeenCalledWith("s1", { agent: "build", text: "> hi\n\nwhy?\n\nanswer" }));
    await waitFor(() => expect(view.container.querySelector("[data-quote-chip]")).toBeNull());
    add("again");
    await waitFor(() => expect(comment(view).value).toBe(""));
  });
  it("clears the comment when the session changes", async () => {
    const { view, add, setSid } = setupC(vi.fn(async () => ({})));
    add("x");
    await waitFor(() => expect(comment(view)).toBeTruthy());
    fireEvent.input(comment(view), { target: { value: "note" } });
    setSid("s2");
    await waitFor(() => expect(view.container.querySelector("[data-quote-chip]")).toBeNull());
    add("y");
    await waitFor(() => expect(comment(view).value).toBe(""));
  });
});
describe("Composer shell lines", () => {
  const send = (view: ReturnType<typeof setup>["view"], text: string) => {
    const box = view.getByLabelText("Prompt") as HTMLTextAreaElement;
    fireEvent.input(box, { target: { value: text } });
    fireEvent.keyDown(box, { key: "Enter" });
    return box;
  };
  const withShell = (shell: ReturnType<typeof vi.fn>) => {
    const prompt = vi.fn(async () => ({}));
    const r = setup(prompt);
    (r.client as unknown as { session: Record<string, unknown> }).session.shell = shell;
    return { ...r, prompt };
  };
  it("runs `!ls` through session.shell, not prompt, and clears the box", async () => {
    const shell = vi.fn(async () => ({}));
    const { view, prompt } = withShell(shell);
    const box = send(view, "!ls");
    await waitFor(() => expect(shell).toHaveBeenCalledWith("s1", { command: "ls" }));
    await waitFor(() => expect(box.value).toBe(""));
    expect(prompt).not.toHaveBeenCalled();
  });
  it("shows the shell hint while the text starts with !", () => {
    const { view } = withShell(vi.fn());
    const box = view.getByLabelText("Prompt") as HTMLTextAreaElement;
    fireEvent.input(box, { target: { value: "!ls" } });
    expect(view.container.querySelector("[data-shell-hint]")).toBeTruthy();
    fireEvent.input(box, { target: { value: "ls" } });
    expect(view.container.querySelector("[data-shell-hint]")).toBeNull();
  });
  it("sends nothing and shows a message for an empty `!`", async () => {
    const shell = vi.fn(async () => ({}));
    const { view, prompt } = withShell(shell);
    const box = send(view, "!");
    await waitFor(() => expect(view.getByRole("alert")).toBeTruthy());
    expect(shell).not.toHaveBeenCalled();
    expect(prompt).not.toHaveBeenCalled();
    expect(box.value).toBe("!");
  });
  it.each([
    [409, "Wait for the current turn"],
    [403, "denied by rule"],
  ])("keeps the text and shows the error on %s", async (status, text) => {
    const err = new RequestError("server", "session.shell", status, { error: { code: "x", message: "denied by rule", retryable: false } } as never);
    const { view } = withShell(vi.fn(async () => Promise.reject(err)));
    const box = send(view, "!rm x");
    await waitFor(() => expect(view.getByRole("alert").textContent).toContain(text));
    expect(box.value).toBe("!rm x");
  });
});
