import { Route, Router } from "@solidjs/router";
import { cleanup, render, screen, waitFor, fireEvent } from "@solidjs/testing-library";
import { RequestError, type ProjectInfo, type SessionInfo } from "@bellucode/client";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../src/events/provider";
import { Home, formatRelative, sortSessions } from "../src/home/home";
import { NewSession, titleProblem } from "../src/new-session/new-session";
import { FOCUS_SEARCH_EVENT } from "../src/shell/nav-sidebar";
import { ShellDataProvider } from "../src/shell/shell-data";

const info = (id: string, updated: number): SessionInfo => ({
  agent: "build", busy: false, cost: 0, id, project_id: "p", time_created: 1, time_updated: updated,
  title: `T-${id}`, tokens_input: 0, tokens_output: 0, tokens_cache_read: 0, tokens_cache_write: 0, title_auto: false,
});

const project = (id: string, name: string): ProjectInfo => ({
  id, name, root: `/work/${id}`, color: "", current: false, git: false, last_used: 0, time_created: 1,
});
afterEach(cleanup);
function fake(session: Record<string, unknown>, projects: ProjectInfo[] = []): BelluClient {
  return {
    session,
    project: { list: async () => ({ data: projects }) },
    subscribe: () => () => {},
    model: { default: async () => ({ provider_id: "a", model_id: "m", name: "M", source: "fallback" }), list: async () => ({ data: [] }) },
    provider: { list: async () => ({ data: [] }) },
    agent: { list: async () => ({ data: [] }) },
  } as unknown as BelluClient;
}
function mount(client: BelluClient) {
  return render(() => (
    <AppEventsProvider client={client}>
      <ShellDataProvider>
        <Router>
          <Route path="/" component={Home} />
          <Route path="/new-session" component={NewSession} />
          <Route path="/session/:id" component={() => <p>opened</p>} />
        </Router>
      </ShellDataProvider>
    </AppEventsProvider>
  ));
}

describe("sortSessions", () => {
  it("orders newest update first", () => {
    expect(sortSessions([info("a", 1), info("b", 3), info("c", 2)]).map((s) => s.id)).toEqual(["b", "c", "a"]);
  });
});

describe("formatRelative", () => {
  it("formats minutes, hours and days", () => {
    expect(formatRelative(0, 5 * 60000)).toBe("5m ago");
    expect(formatRelative(0, 3 * 3600000)).toBe("3h ago");
    expect(formatRelative(0, 2 * 86400000)).toBe("2d ago");
  });
});
describe("Home", () => {
  it("shows the brand, the location chip and the composer", async () => {
    window.history.pushState({}, "", "/");
    mount(fake({ list: async () => ({ data: [] }) }));
    expect(screen.getByText("bellu code")).toBeTruthy();
    expect(screen.getByLabelText("Run session in")).toBeTruthy();
    expect(screen.getByLabelText("Prompt")).toBeTruthy();
    expect(screen.getByText("Start with a plan")).toBeTruthy();
  });
  it("focuses the prompt when session search is requested", async () => {
    window.history.pushState({}, "", "/");
    mount(fake({ list: async () => ({ data: [] }) }));
    const box = screen.getByLabelText("Prompt");
    window.dispatchEvent(new Event(FOCUS_SEARCH_EVENT));
    expect(document.activeElement).toBe(box);
  });
  it("lists projects in the location picker", async () => {
    window.history.pushState({}, "", "/");
    mount(fake({ list: async () => ({ data: [info("a", 1)] }) }, [project("p", "Alpha")]));
    fireEvent.click(screen.getByLabelText("Run session in"));
    await waitFor(() => expect(screen.getByText("This computer")).toBeTruthy());
    fireEvent.click(await screen.findByText("Other projects"));
    expect(await screen.findByText("Alpha")).toBeTruthy();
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
