import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../events/provider";
import { ContextTab } from "./context-tab";

afterEach(cleanup);

const STATS = {
  assistant_messages: 3, cache_read: 11, cache_write: 12, cost: 1.236, created: 0, input: 1500, last_activity: 0,
  limit: 256000, model: "fake/m", output: 700, provider: "fake", reasoning: 9, user_messages: 4,
};
const CTX = { model: "fake/m", limit: 256000, used: 21000, measured: true, parts: [{ kind: "tools", tokens: 4400 }, { kind: "conversation", tokens: 7200 }] };

function setup() {
  const session = {
    stats: vi.fn(async () => STATS),
    context: vi.fn(async () => CTX),
    system: vi.fn(async () => ({ blocks: ["<b>one</b>", "two"] })),
    model_messages: vi.fn(async () => ({ messages: [{ role: "user", text: "hi" }] })),
    export: vi.fn(),
  };
  const client = { subscribe: () => () => {}, session } as unknown as BelluClient;
  render(() => (
    <AppEventsProvider client={client}>
      <ContextTab sessionId="s" />
    </AppEventsProvider>
  ));
  return { session };
}

describe("ContextTab", () => {
  it("shows the error with Retry instead of Loading when stats fail, and recovers", async () => {
    const { session } = setup();
    session.stats.mockReset();
    cleanup();
    let fail = true;
    session.stats.mockImplementation(async () => {
      if (fail) throw new Error("Internal Server Error");
      return STATS;
    });
    const client = { subscribe: () => () => {}, session } as unknown as BelluClient;
    render(() => (
      <AppEventsProvider client={client}>
        <ContextTab sessionId="s" />
      </AppEventsProvider>
    ));
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("Retry");
    expect(screen.queryByText("Loading…")).toBeNull();
    fail = false;
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    await waitFor(() => expect(document.querySelector('[data-stat="input"] dd')?.textContent).toBe("1,500"));
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("renders every stat and the usage breakdown", async () => {
    setup();
    await waitFor(() => expect(document.querySelector('[data-stat="input"] dd')?.textContent).toBe("1,500"));
    expect(document.querySelector('[data-stat="model"] dd')?.textContent).toBe("fake/m");
    expect(document.querySelector('[data-stat="cost"] dd')?.textContent).toBe("$1.24");
    expect(document.querySelectorAll("[data-stat]").length).toBe(13);
    await waitFor(() => expect(document.querySelector('[data-usage-kind="tools"]')?.textContent).toContain("4.4K"));
  });

  it("loads system prompt and raw messages only when opened, as text", async () => {
    const { session } = setup();
    await screen.findByText("Session context");
    expect(session.system).not.toHaveBeenCalled();
    expect(session.model_messages).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: /System prompt/ }));
    await waitFor(() => expect(document.querySelector('[data-section-text="system"]')?.textContent).toContain("<b>one</b>"));
    expect(document.querySelector('[data-section-text="system"] b')).toBeNull();
    expect(session.model_messages).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: /Raw messages/ }));
    await waitFor(() => expect(document.querySelector('[data-section-text="raw"]')?.textContent).toContain('"role": "user"'));
  });

  it("refreshes stats when a step ends", async () => {
    let fire: ((e: { type: string; data: unknown }) => void) | undefined;
    const session = { stats: vi.fn(async () => STATS), context: vi.fn(async () => CTX), system: vi.fn(), model_messages: vi.fn(), export: vi.fn() };
    const client = {
      subscribe: (o: { onEvent: (e: { type: string; data: unknown }) => void }) => ((fire = o.onEvent), () => {}),
      session,
    } as unknown as BelluClient;
    render(() => (
      <AppEventsProvider client={client}>
        <ContextTab sessionId="s" />
      </AppEventsProvider>
    ));
    await waitFor(() => expect(session.stats).toHaveBeenCalledTimes(1));
    fire?.({ type: "step.ended", data: { session_id: "s" } });
    await waitFor(() => expect(session.stats).toHaveBeenCalledTimes(2));
  });
});
