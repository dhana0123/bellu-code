import { MemoryRouter, Route } from "@solidjs/router";
import { cleanup, fireEvent, render, waitFor } from "@solidjs/testing-library";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { effortKey } from "../composer/logic/picks";
import { Composer } from "./composer";

const models = (p: string) => [
  { provider_id: p, model_id: "wide", name: "Wide", reasoning: true, efforts: ["low", "medium", "high", "xhigh"] },
  { provider_id: p, model_id: "toggle", name: "Toggle", reasoning: true, efforts: ["off", "medium"] },
  { provider_id: p, model_id: "narrow", name: "Narrow", reasoning: true, efforts: ["minimal", "high"] },
  { provider_id: p, model_id: "plain", name: "Plain", reasoning: false, efforts: [] },
];

function setup(provider: string, defaultModel: string) {
  const client = {
    subscribe: () => () => {},
    agent: { list: async () => ({ data: [] }) },
    model: {
      list: async () => ({ data: models(provider) }),
      default: async () => ({ provider_id: provider, model_id: defaultModel, name: defaultModel, source: "fallback" }),
    },
    provider: { list: async () => ({ data: [{ id: provider, name: provider, has_credentials: true, usable: true }] }) },
    session: { prompt: vi.fn(async () => ({})), interrupt: vi.fn(async () => ({})) },
  } as unknown as BelluClient;
  return render(() => (
    <AppEventsProvider client={client}>
      <MemoryRouter>
        <Route path="/" component={() => <Composer sessionId={`s-${provider}`} busy={false} />} />
      </MemoryRouter>
    </AppEventsProvider>
  ));
}

const chip = (v: { container: HTMLElement }) => v.container.querySelector("[data-effort-chip]") as HTMLElement | null;
const optionValues = () => Array.from(document.querySelectorAll("[data-effort-option]")).map((o) => o.getAttribute("data-effort-option"));

async function openEffortMenu(v: { container: HTMLElement }, count: number) {
  const trigger = chip(v)!;
  fireEvent.pointerDown(trigger, { button: 0, pointerType: "mouse", ctrlKey: false });
  if (!document.querySelector("[data-effort-option]")) fireEvent.keyDown(trigger, { key: "Enter" });
  await waitFor(() => expect(document.querySelectorAll("[data-effort-option]").length).toBe(count));
}

async function switchTo(v: { container: HTMLElement }, provider: string, id: string) {
  fireEvent.click(v.container.querySelector("[data-model-chip]")!);
  const option = await waitFor(() => {
    const el = document.querySelector(`[data-model-option="${provider}/${id}"]`) as HTMLElement | null;
    expect(el).toBeTruthy();
    return el!;
  });
  fireEvent.click(option);
}

beforeEach(() => localStorage.clear());
afterEach(cleanup);

describe("Composer effort list", () => {
  it("shows exactly the model's listed options (Req 5.4)", async () => {
    const view = setup("e1", "wide");
    await waitFor(() => expect(chip(view)).toBeTruthy());
    await openEffortMenu(view, 4);
    expect(optionValues()).toEqual(["low", "medium", "high", "xhigh"]);
  });

  it("labels a [off, medium] list as Off and On (Req 5.5)", async () => {
    const view = setup("e2", "toggle");
    await waitFor(() => expect(chip(view)?.textContent).toContain("On"));
    await openEffortMenu(view, 2);
    expect(Array.from(document.querySelectorAll("[data-effort-option]")).map((o) => o.textContent?.trim())).toEqual(["Off", "On"]);
  });

  it("shows the list default when switching to a model that lacks the stored effort (Req 5.4)", async () => {
    localStorage.setItem(effortKey("e3/wide"), "xhigh");
    localStorage.setItem(effortKey("e3/narrow"), "xhigh");
    const view = setup("e3", "wide");
    await waitFor(() => expect(chip(view)?.getAttribute("data-effort")).toBe("xhigh"));
    await switchTo(view, "e3", "narrow");
    // narrow has no medium, so the lowest active effort shows
    expect(chip(view)?.getAttribute("data-effort")).toBe("minimal");
  });

  it("hides the picker for a model with an empty list (Req 5.6)", async () => {
    const view = setup("e4", "wide");
    await waitFor(() => expect(chip(view)).toBeTruthy());
    await switchTo(view, "e4", "plain");
    expect(chip(view)).toBeNull();
  });
});
