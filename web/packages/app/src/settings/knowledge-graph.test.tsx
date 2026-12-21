import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { MemoryRouter, Route, createMemoryHistory } from "@solidjs/router";
import { createSignal } from "solid-js";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { IntelState } from "../scanners/intel";
import type { IntelController } from "../scanners/intel-banner";
import type { OwnGraphApi } from "../setup/own-graph-logic";
import { OwnGraphButton } from "../setup/own-graph-button";
import { KnowledgeGraphPage } from "./knowledge-graph";

afterEach(cleanup);

const graph = (configured: boolean, url = ""): OwnGraphApi => ({
  get: vi.fn(async () => ({ configured, url })),
  test: vi.fn(async () => ({ ok: true })) as never,
  save: vi.fn(async () => ({ configured: true, url: "https://graph.example" })),
  remove: vi.fn(async () => ({ configured: false })),
});
const vulnApi = (label = "Basic · OSV") => ({ source: async () => ({ kind: label === "Bellu Intel" ? "hosted" : "basic", label }) });
function intel(initial: IntelState) {
  const [state, setState] = createSignal<IntelState>(initial);
  const ctl = {
    state,
    load: vi.fn(async () => undefined),
    signIn: vi.fn(async () => undefined),
    useCode: vi.fn(async () => undefined),
    cancel: vi.fn(),
    disconnect: vi.fn(async () => setState({ type: "disconnected" })),
    dispose: vi.fn(),
  };
  return ctl as unknown as IntelController & typeof ctl;
}
function mount(opts: { intel: IntelController; ownGraph: OwnGraphApi; label?: string }) {
  render(() => <KnowledgeGraphPage createIntel={() => opts.intel} ownGraph={opts.ownGraph} vulnApi={vulnApi(opts.label)} />);
}

describe("KnowledgeGraphPage", () => {
  it("shows the Bellu Intel card as connected with the email and Disconnect", async () => {
    const ctl = intel({ type: "connected", email: "ana@example.com" });
    mount({ intel: ctl, ownGraph: graph(false), label: "Bellu Intel" });
    const card = document.querySelector("[data-part='intel-card']")!;
    expect(card.getAttribute("data-state")).toBe("connected");
    expect(card.querySelector("[data-part='connected-badge']")).toBeTruthy();
    screen.getByText("Signed in as ana@example.com");
    await screen.findByText("Bellu Intel", { selector: "[data-part='active-source'] span" });
    fireEvent.click(screen.getByRole("button", { name: "Disconnect" }));
    expect(ctl.disconnect).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(screen.getByRole("button", { name: "Sign in to Bellu Intel" })).toBeTruthy());
  });
  it("offers sign-in when Bellu Intel is not connected", () => {
    const ctl = intel({ type: "disconnected" });
    mount({ intel: ctl, ownGraph: graph(false) });
    expect(document.querySelector("[data-part='connected-badge']")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Sign in to Bellu Intel" }));
    expect(ctl.signIn).toHaveBeenCalledTimes(1);
  });
  it("shows Add server when no own graph is connected and opens the dialog", async () => {
    mount({ intel: intel({ type: "disconnected" }), ownGraph: graph(false) });
    await screen.findByText("No server connected");
    fireEvent.click(screen.getByRole("button", { name: "Add server" }));
    await screen.findByText("Use your own graph");
  });
  it("lists the connected own graph server with its URL and Change", async () => {
    mount({ intel: intel({ type: "disconnected" }), ownGraph: graph(true, "https://graph.internal:8443") });
    const url = await waitFor(() => {
      const el = document.querySelector("[data-part='own-graph-url']")!;
      expect(el.textContent).toBe("https://graph.internal:8443");
      return el;
    });
    expect(url.closest("[data-part='own-graph-server']")!.querySelector("[data-part='connected-badge']")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Add server" })).toBeNull();
    screen.getByRole("button", { name: "Change" });
  });
});

describe("OwnGraphButton", () => {
  it("opens the Security knowledge graph settings page", async () => {
    const history = createMemoryHistory();
    history.set({ value: "/security/findings" });
    render(() => (
      <MemoryRouter history={history}>
        <Route path="/security/findings" component={() => <OwnGraphButton />} />
        <Route path="/settings/:page" component={() => <p>settings page</p>} />
      </MemoryRouter>
    ));
    fireEvent.click(screen.getByRole("button", { name: "Host your own graph" }));
    await screen.findByText("settings page");
    expect(history.get()).toBe("/settings/knowledge-graph");
  });
});
