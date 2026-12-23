import { Route, Router } from "@solidjs/router";
import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../src/events/provider";
import { Home } from "../src/home/home";
import { ShellDataProvider } from "../src/shell/shell-data";

afterEach(cleanup);

function mount(over: Record<string, unknown> = {}, url = "/") {
  const create = vi.fn(async () => ({ id: "ses_new" }));
  const prompt = vi.fn(async () => ({}));
  const client = {
    subscribe: () => () => {},
    session: { create, prompt, list: async () => ({ data: [] }) },
    project: { list: async () => ({ data: [] }) },
    model: {
      default: async () => ({ provider_id: "a", model_id: "m1", name: "Model One", source: "fallback" }),
      list: async () => ({ data: [{ provider_id: "a", model_id: "m1", name: "Model One" }] }),
    },
    provider: { list: async () => ({ data: [{ id: "a", name: "A", has_credentials: true, usable: true }] }) },
    agent: { list: async () => ({ data: [] }) },
    ...over,
  } as unknown as BelluClient;
  window.history.pushState({}, "", url);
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
  return { create, prompt };
}

describe("home composer", () => {
  it("puts ?prompt= in the box ready to send and clears it from the address", async () => {
    const { prompt } = mount({}, "/?prompt=" + encodeURIComponent("Help me create a new Bellu Code skill."));
    const box = (await screen.findByLabelText("Prompt")) as HTMLTextAreaElement;
    await waitFor(() => expect(box.value).toBe("Help me create a new Bellu Code skill."));
    await waitFor(() => expect(window.location.search).toBe(""));
    await waitFor(() => expect(screen.getByText("Default · Model One")).toBeTruthy());
    fireEvent.keyDown(box, { key: "Enter" });
    await waitFor(() => expect(prompt).toHaveBeenCalledWith("ses_new", { agent: "build", text: "Help me create a new Bellu Code skill." }));
  });
  it("creates a session, sends the prompt and opens the session", async () => {
    const { create, prompt } = mount();
    await waitFor(() => expect(screen.getByText("Default · Model One")).toBeTruthy());
    const box = screen.getByLabelText("Prompt");
    fireEvent.input(box, { target: { value: "  fix the login bug  " } });
    fireEvent.keyDown(box, { key: "Enter" });
    await waitFor(() => expect(document.querySelector("[data-opened]")).toBeTruthy());
    expect(create).toHaveBeenCalledWith({});
    expect(prompt).toHaveBeenCalledWith("ses_new", { agent: "build", text: "fix the login bug" });
  });

  it("keeps the prompt and shows the error when the session cannot be made", async () => {
    mount({ session: { create: vi.fn().mockRejectedValue(new Error("server down")), prompt: vi.fn(), list: async () => ({ data: [] }) } });
    await waitFor(() => expect(screen.getByText("Default · Model One")).toBeTruthy());
    const box = screen.getByLabelText("Prompt") as HTMLTextAreaElement;
    fireEvent.input(box, { target: { value: "hello" } });
    fireEvent.keyDown(box, { key: "Enter" });
    await waitFor(() => expect(document.querySelector("[data-home-error]")?.textContent).toContain("server down"));
    expect(box.value).toBe("hello");
  });

  it("offers the provider link when no model is usable", async () => {
    const { RequestError } = await import("@bellucode/client");
    mount({
      model: {
        default: async () => {
          throw new RequestError("not_found", "model.default", 404, { error: { code: "not_found", message: "no model", retryable: false } });
        },
        list: async () => ({ data: [] }),
      },
    });
    await waitFor(() => expect(document.querySelector("[data-add-provider-key]")).toBeTruthy());
  });

  it("fills the prompt from a suggestion", async () => {
    mount();
    fireEvent.click(document.querySelector("[data-suggestion='Debug an issue']")!);
    expect((screen.getByLabelText("Prompt") as HTMLTextAreaElement).value).toContain("root cause");
  });
});
