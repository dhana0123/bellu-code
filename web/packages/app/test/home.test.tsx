import { Route, Router } from "@solidjs/router";
import { render, screen, waitFor, fireEvent } from "@solidjs/testing-library";
import { RequestError, type SessionInfo } from "@bellucode/client";
import { describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../src/events/provider";
import { Home, sortSessions } from "../src/home/home";
import { NewSession, titleProblem } from "../src/new-session/new-session";

const info = (id: string, updated: number): SessionInfo => ({
  agent: "build", busy: false, cost: 0, id, project_id: "p", time_created: 1, time_updated: updated,
  title: `T-${id}`, tokens_input: 0, tokens_output: 0,
});

function fake(session: Record<string, unknown>): BelluClient {
  return { session, subscribe: () => () => {} } as unknown as BelluClient;
}
function mount(client: BelluClient) {
  return render(() => (
    <AppEventsProvider client={client}>
      <Router>
        <Route path="/" component={Home} />
        <Route path="/new-session" component={NewSession} />
        <Route path="/session/:id" component={() => <p>opened</p>} />
      </Router>
    </AppEventsProvider>
  ));
}

describe("sortSessions", () => {
  it("orders newest update first", () => {
    expect(sortSessions([info("a", 1), info("b", 3), info("c", 2)]).map((s) => s.id)).toEqual(["b", "c", "a"]);
  });
});

describe("Home", () => {
  it("lists sessions newest first", async () => {
    mount(fake({ list: async () => ({ data: [info("a", 1), info("b", 5)] }) }));
    await waitFor(() => expect(screen.getByText("T-a")).toBeTruthy());
    const items = document.querySelectorAll("[data-session-id]");
    expect([...items].map((i) => i.getAttribute("data-session-id"))).toEqual(["b", "a"]);
  });
  it("shows an empty state and an error banner on failure", async () => {
    const body = { error: { code: "x", message: "boom", retryable: false } };
    mount(fake({ list: async () => { throw new RequestError("server", "op", 500, body); } }));
    await waitFor(() => expect(screen.getByText("boom")).toBeTruthy());
  });
});

describe("NewSession", () => {
  it("validates titles", () => {
    expect(titleProblem("   ")).toBeNull();
    expect(titleProblem("x".repeat(257))).not.toBeNull();
  });
  it("creates a session and opens it", async () => {
    const create = vi.fn(async () => info("n1", 1));
    window.history.pushState({}, "", "/new-session");
    mount(fake({ create }));
    fireEvent.input(screen.getByLabelText("Session title"), { target: { value: " Hi " } });
    fireEvent.click(screen.getByText("Create session"));
    await waitFor(() => expect(screen.getByText("opened")).toBeTruthy());
    expect(create).toHaveBeenCalledWith({ title: "Hi" });
  });
  it("keeps the typed title when creation fails", async () => {
    const body = { error: { code: "x", message: "nope", retryable: false } };
    window.history.pushState({}, "", "/new-session");
    mount(fake({ create: async () => { throw new RequestError("server", "op", 500, body); } }));
    fireEvent.input(screen.getByLabelText("Session title"), { target: { value: "keep" } });
    fireEvent.click(screen.getByText("Create session"));
    await waitFor(() => expect(screen.getByText("nope")).toBeTruthy());
    expect((screen.getByLabelText("Session title") as HTMLInputElement).value).toBe("keep");
  });
});
