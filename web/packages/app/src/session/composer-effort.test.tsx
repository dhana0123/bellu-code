import { MemoryRouter, Route } from "@solidjs/router";
import { cleanup, fireEvent, render, waitFor } from "@solidjs/testing-library";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { effortKey } from "../composer/logic/picks";
import { Composer } from "./composer";

// Each test uses its own provider so effort keys never leak between tests.
const models = (p: string) => [
  { provider_id: p, model_id: "think", name: "Thinker", reasoning: true, efforts: ["off", "low", "medium", "high"] },
  { provider_id: p, model_id: "plain", name: "Plain", reasoning: false, efforts: [] },
];

function setup(provider: string, defaultModel: "think" | "plain") {
  const prompt = vi.fn(async () => ({}));
  const client = {
    subscribe: () => () => {},
    agent: { list: async () => ({ data: [] }) },
    model: {
      list: async () => ({ data: models(provider) }),
      default: async () => ({ provider_id: provider, model_id: defaultModel, name: defaultModel, source: "fallback" }),
    },
    provider: { list: async () => ({ data: [{ id: provider, name: provider, has_credentials: true, usable: true }] }) },
    session: { prompt, interrupt: vi.fn(async () => ({})) },
  } as unknown as BelluClient;
  const view = render(() => (
    <AppEventsProvider client={client}>
      <MemoryRouter>
        <Route path="/" component={() => <Composer sessionId={`s-${provider}`} busy={false} />} />
      </MemoryRouter>
    </AppEventsProvider>
  ));
  return { view, prompt };
}

const chip = (v: { container: HTMLElement }) => v.container.querySelector("[data-effort-chip]") as HTMLElement | null;

async function openEffortMenu(v: { container: HTMLElement }) {
  const trigger = chip(v)!;
  fireEvent.pointerDown(trigger, { button: 0, pointerType: "mouse", ctrlKey: false });
  if (!document.querySelector("[data-effort-option]")) fireEvent.keyDown(trigger, { key: "Enter" });
  await waitFor(() => expect(document.querySelectorAll("[data-effort-option]").length).toBe(4));
}

async function send(v: { getByLabelText: (s: string) => HTMLElement }, text: string) {
  const box = v.getByLabelText("Prompt") as HTMLTextAreaElement;
  fireEvent.input(box, { target: { value: text } });
  fireEvent.keyDown(box, { key: "Enter" });
}

beforeEach(() => localStorage.clear());
afterEach(cleanup);

describe("Composer reasoning effort", () => {
  it("offers off, low, medium and high with the current effort checked (Req 1.1)", async () => {
    const { view } = setup("p1", "think");
    await waitFor(() => expect(chip(view)?.getAttribute("data-effort")).toBe("medium"));
    await openEffortMenu(view);
    const opts = Array.from(document.querySelectorAll("[data-effort-option]"));
    expect(opts.map((o) => o.getAttribute("data-effort-option"))).toEqual(["off", "low", "medium", "high"]);
    const checked = opts.filter((o) => o.querySelector("svg")).map((o) => o.getAttribute("data-effort-option"));
    expect(checked).toEqual(["medium"]);
  });

  it("hides the picker for a model without reasoning and keeps other saved efforts (Req 1.2)", async () => {
    localStorage.setItem(effortKey("p2/think"), "high");
    const { view } = setup("p2", "plain");
    await waitFor(() => expect(view.container.querySelector("[data-model-chip]")?.textContent).toContain("plain"));
    expect(chip(view)).toBeNull();
    expect(localStorage.getItem(effortKey("p2/think"))).toBe("high");
  });

  it("shows the switched-to model's saved effort in the same render as the switch (Req 1.4)", async () => {
    localStorage.setItem(effortKey("p3/think"), "low");
    const { view } = setup("p3", "plain");
    // Wait until the model list is loaded so the option for the reasoning model exists.
    fireEvent.click(view.container.querySelector("[data-model-chip]")!);
    const option = await waitFor(() => {
      const el = document.querySelector('[data-model-option="p3/think"]') as HTMLElement | null;
      expect(el).toBeTruthy();
      return el!;
    });
    expect(chip(view)).toBeNull();
    fireEvent.click(option);
    // No await between the pick and the check.
    expect(chip(view)?.getAttribute("data-effort")).toBe("low");
  });

  it("restores the saved effort from storage and sends it with the first prompt (Req 1.7, 2.1)", async () => {
    localStorage.setItem(effortKey("p4/think"), "off");
    const { view, prompt } = setup("p4", "think");
    await waitFor(() => expect(chip(view)?.getAttribute("data-effort")).toBe("off"));
    await send(view, "hello");
    await waitFor(() => expect(prompt).toHaveBeenCalledWith("s-p4", { agent: "build", text: "hello", reasoning_effort: "off" }));
  });

  it("sends a newly picked effort and saves it for that model", async () => {
    const { view, prompt } = setup("p5", "think");
    await waitFor(() => expect(chip(view)?.getAttribute("data-effort")).toBe("medium"));
    await openEffortMenu(view);
    const high = document.querySelector('[data-effort-option="high"]') as HTMLElement;
    high.focus();
    fireEvent.keyDown(high, { key: "Enter" });
    await waitFor(() => expect(chip(view)?.getAttribute("data-effort")).toBe("high"));
    expect(localStorage.getItem(effortKey("p5/think"))).toBe("high");
    await send(view, "go");
    await waitFor(() => expect(prompt).toHaveBeenCalledWith("s-p5", { agent: "build", text: "go", reasoning_effort: "high" }));
  });

  it("omits reasoning_effort for a model without reasoning (Req 2.2)", async () => {
    localStorage.setItem(effortKey("p6/plain"), "high");
    const { view, prompt } = setup("p6", "plain");
    await waitFor(() => expect(view.container.querySelector("[data-model-chip]")?.textContent).toContain("plain"));
    await send(view, "hi");
    await waitFor(() => expect(prompt).toHaveBeenCalledWith("s-p6", { agent: "build", text: "hi" }));
  });
});
