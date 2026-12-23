import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { createMemoryHistory, MemoryRouter, Route, useLocation } from "@solidjs/router";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ThemeProvider } from "@bellucode/ui";
import { AppEventsProvider, type BelluClient } from "../../events/provider";
import { Shell } from "../shell";

const now = Date.now();
const SESSIONS = [
  { id: "s1", project_id: "prj_1", title: "Bug repro and fix", time_updated: now - 1000 },
  { id: "s2", project_id: "prj_1", title: "Agentic mode explanation", time_updated: now - 500 },
];
function fakeClient(sessions = SESSIONS) {
  const session = { list: vi.fn(async () => ({ data: sessions })) };
  const project = {
    list: vi.fn(async () => ({ data: [{ id: "prj_1", name: "Alpha", root: "/w/alpha", color: "", current: true, git: false, last_used: 0, time_created: 1 }] })),
  };
  const fs = { find: vi.fn(async () => ({ paths: ["src/app/main.ts"] })) };
  return { client: { subscribe: vi.fn(() => () => {}), session, project, fs } as unknown as BelluClient, fs };
}

function Where() {
  const loc = useLocation();
  return <p data-testid="where">{loc.pathname}</p>;
}

function mount(path = "/", sessions = SESSIONS) {
  const { client, fs } = fakeClient(sessions);
  const history = createMemoryHistory();
  history.set({ value: path, replace: true });
  render(() => (
    <ThemeProvider>
      <AppEventsProvider client={client}>
        <MemoryRouter history={history} root={Shell}>
          <Route path="*" component={Where} />
        </MemoryRouter>
      </AppEventsProvider>
    </ThemeProvider>
  ));
  return { fs };
}

const ctrl = (key: string, extra: KeyboardEventInit = {}) => fireEvent.keyDown(window, { key, ctrlKey: true, ...extra });
const field = () => document.querySelector<HTMLInputElement>("[data-search-input]");
// Kobalte keeps the content for its exit animation, so a closed modal is gone or marked data-closed.
const closed = () => {
  const el = document.querySelector("[data-search-modal]");
  return !el || el.hasAttribute("data-closed");
};
const where = () => screen.getByTestId("where").textContent;
const type = (value: string) => fireEvent.input(field()!, { target: { value } });

describe("search modal", () => {
  afterEach(() => cleanup());

  it("Mod+K opens it with focus in the field, Escape closes it and the route stays", async () => {
    mount("/customize");
    await screen.findByText("Bug repro and fix");
    ctrl("k");
    await waitFor(() => expect(document.activeElement).toBe(field()));
    expect(field()!.placeholder).toBe("Search sessions, files, and actions…");
    expect(document.querySelector('[data-search-tab="all"]')?.getAttribute("aria-selected")).toBe("true");
    expect(where()).toBe("/customize");
    fireEvent.keyDown(field()!, { key: "Escape" });
    await waitFor(() => expect(closed()).toBe(true));
  });

  it("filters sessions and opens the chosen one with Down and Enter", async () => {
    mount();
    await screen.findByText("Bug repro and fix");
    ctrl("k");
    await waitFor(() => expect(closed()).toBe(false));
    // Newest first: s2, then s1.
    const rows = () => [...document.querySelectorAll('[data-search-group="sessions"] [role=option]')].map((r) => r.getAttribute("data-search-item"));
    expect(rows()).toEqual(["s:s2", "s:s1"]);
    // Rows: the project Alpha, then s2, then s1.
    fireEvent.keyDown(field()!, { key: "ArrowDown" });
    fireEvent.keyDown(field()!, { key: "ArrowDown" });
    expect(field()!.getAttribute("aria-activedescendant")).toBe("search-opt-2");
    fireEvent.keyDown(field()!, { key: "Enter" });
    await waitFor(() => expect(where()).toBe("/session/s1"));
    expect(closed()).toBe(true);

    ctrl("k");
    await waitFor(() => expect(closed()).toBe(false));
    type("bug fix");
    expect(rows()).toEqual(["s:s1"]);
  });

  it("Mod+Right cycles the tabs", async () => {
    mount();
    ctrl("k");
    await waitFor(() => expect(closed()).toBe(false));
    const selected = () => document.querySelector('[role=tab][aria-selected="true"]')?.getAttribute("data-search-tab");
    for (const t of ["projects", "sessions", "all"]) {
      fireEvent.keyDown(field()!, { key: "ArrowRight", ctrlKey: true });
      expect(selected()).toBe(t);
    }
  });

  it("outside a session there is no Files tab and no file request", async () => {
    const { fs } = mount("/projects");
    ctrl("k");
    await waitFor(() => expect(closed()).toBe(false));
    expect([...document.querySelectorAll("[role=tab]")].map((t) => t.getAttribute("data-search-tab"))).toEqual(["all", "projects", "sessions"]);
    type("main");
    await new Promise((r) => setTimeout(r, 250));
    expect(fs.find).not.toHaveBeenCalled();
    expect(document.querySelector('[data-search-group="files"]')).toBeNull();
  });

  it("lists projects and a picked project opens the Home composer with it selected", async () => {
    mount("/customize");
    await screen.findByText("Bug repro and fix");
    ctrl("k");
    await waitFor(() => expect(closed()).toBe(false));
    expect(document.querySelector('[data-search-group="projects"] [data-search-item="p:prj_1"]')?.textContent).toContain("Alpha");
    type("alp");
    fireEvent.click(document.querySelector('[data-search-item="p:prj_1"]')!);
    await waitFor(() => expect(where()).toBe("/"));
    expect(JSON.parse(localStorage.getItem("bellu.projects.selection")!).projectId).toBe("prj_1");
    expect(localStorage.getItem("bellu.home.project")).toBe("prj_1");
  });

  it("in a session it has a Files tab and searches files once after the pause", async () => {
    const { fs } = mount("/session/s1");
    ctrl("k");
    await waitFor(() => expect(closed()).toBe(false));
    expect(document.querySelector('[data-search-tab="files"]')).toBeTruthy();
    type("m");
    type("ma");
    type("main");
    await waitFor(() => expect(document.querySelector('[data-search-item="f:src/app/main.ts"]')).toBeTruthy());
    expect(fs.find).toHaveBeenCalledTimes(1);
    expect(fs.find).toHaveBeenCalledWith("s1", { query: "main", limit: 8 });
    fireEvent.click(document.querySelector('[data-search-item="f:src/app/main.ts"]')!);
    await waitFor(() => expect(document.querySelector("[data-dock]")).toBeTruthy());
    expect(where()).toBe("/session/s1");
  });

  it("an action runs its handler: Projects goes to /projects", async () => {
    mount();
    ctrl("k");
    await waitFor(() => expect(closed()).toBe(false));
    type("projects");
    fireEvent.click(document.querySelector('[data-search-item="a:projects"]')!);
    await waitFor(() => expect(where()).toBe("/projects"));
  });

  it("Mod+B goes to Projects", async () => {
    mount();
    ctrl("b");
    await waitFor(() => expect(where()).toBe("/projects"));
  });

  it("the sidebar Search button opens the modal without leaving the page", async () => {
    mount("/customize");
    fireEvent.click(screen.getByLabelText("Search sessions"));
    await waitFor(() => expect(closed()).toBe(false));
    expect(where()).toBe("/customize");
  });
});
