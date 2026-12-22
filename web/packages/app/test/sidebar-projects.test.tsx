import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { createMemoryHistory, MemoryRouter, Route } from "@solidjs/router";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ThemeProvider } from "@bellucode/ui";
import { AppEventsProvider, type BelluClient } from "../src/events/provider";
import { PROJECT_VIEW_KEY } from "../src/shell/logic/project-view";
import { Shell } from "../src/shell/shell";

afterEach(() => {
  cleanup();
  localStorage.clear();
});

const proj = (id: string, name: string) => ({ id, name, root: `/work/${id}`, color: "", current: false, git: false, last_used: 0, time_created: 1 });
function mount(path = "/", extra: { projects?: ReturnType<typeof proj>[]; sessions?: object[] } = {}) {
  const sessions = extra.sessions ?? [
    { id: "s1", project_id: "prj_1", title: "First chat", time_updated: 2 },
    { id: "s2", project_id: "prj_1", title: "Second chat", time_updated: 1 },
  ];
  const list = vi.fn(async () => ({ data: sessions }));
  const client = { subscribe: vi.fn(() => () => {}), session: { list },
    project: { list: async () => ({ data: extra.projects ?? [{ ...proj("prj_1", "Alpha"), current: true }] }) },
  } as unknown as BelluClient;
  const history = createMemoryHistory();
  history.set({ value: path });
  render(() => (
    <ThemeProvider>
      <AppEventsProvider client={client}>
        <MemoryRouter root={Shell} history={history}>
          <Route path="/" component={() => <p>home</p>} />
          <Route path="/projects" component={() => <p>projects page</p>} />
          <Route path="/session/:id" component={() => <p>session</p>} />
        </MemoryRouter>
      </AppEventsProvider>
    </ThemeProvider>
  ));
  return { list, history };
}
const toggle = () => document.querySelector("[data-project-toggle]") as HTMLButtonElement;

describe("sidebar projects", () => {
  it("folds a project, keeps the open session in view and remembers the choice", async () => {
    mount("/session/s2");
    await screen.findByText("First chat");
    expect(toggle().getAttribute("aria-expanded")).toBe("true");
    fireEvent.click(toggle());
    expect(toggle().getAttribute("aria-expanded")).toBe("false");
    expect(screen.queryByText("First chat")).toBeNull();
    expect(screen.getByText("Second chat")).toBeTruthy();
    expect(document.querySelector('[data-slot="count"]')?.textContent).toBe("2");
    expect(JSON.parse(localStorage.getItem(PROJECT_VIEW_KEY)!).collapsed).toHaveLength(1);
    fireEvent.click(toggle());
    expect(screen.getByText("First chat")).toBeTruthy();
  });
  it("a folded project shows no sessions when none of them is open", async () => {
    mount("/");
    await screen.findByText("First chat");
    fireEvent.click(toggle());
    await waitFor(() => expect(screen.queryByText("Second chat")).toBeNull());
  });
  it("hides a project that is unticked in the stored view", async () => {
    localStorage.setItem(PROJECT_VIEW_KEY, JSON.stringify({ hidden: ["prj_1"] }));
    mount("/");
    await waitFor(() => expect(screen.getByText("All projects are hidden")).toBeTruthy());
    expect(screen.getByLabelText("Filter repositories")).toBeTruthy();
  });
  it("shows a project without sessions under its real name", async () => {
    mount("/", { projects: [proj("prj_9", "Empty one")], sessions: [] });
    expect(await screen.findByText("Empty one")).toBeTruthy();
    expect(document.querySelector('[data-project="prj_9"]')).toBeTruthy();
  });
  it("hides sessions of a project the server does not list", async () => {
    mount("/", {
      projects: [proj("prj_1", "Alpha")],
      sessions: [
        { id: "s1", project_id: "prj_1", title: "Kept chat", time_updated: 2 },
        { id: "s2", project_id: "prj_gone", title: "Orphan chat", time_updated: 3 },
      ],
    });
    await screen.findByText("Kept chat");
    expect(screen.queryByText("Orphan chat")).toBeNull();
  });
  it("closes a session from the sidebar only and remembers it", async () => {
    mount("/");
    await screen.findByText("First chat");
    fireEvent.click(screen.getByLabelText("Close First chat from the sidebar"));
    await waitFor(() => expect(screen.queryByText("First chat")).toBeNull());
    expect(screen.getByText("Second chat")).toBeTruthy();
    expect(JSON.parse(localStorage.getItem(PROJECT_VIEW_KEY)!).hiddenSessions).toEqual(["s1"]);
  });
  it("opens a new session in an empty project when its heading is clicked", async () => {
    const { history } = mount("/session/x", { projects: [proj("prj_9", "Empty one")], sessions: [] });
    await screen.findByText("Empty one");
    expect(toggle().hasAttribute("aria-expanded")).toBe(false);
    fireEvent.click(toggle());
    await screen.findByText("home");
    expect(history.get()).toBe("/");
    expect(localStorage.getItem("bellu.home.project")).toBe("prj_9");
  });
  it("offers a New session button on each project heading", async () => {
    const { history } = mount("/session/s1");
    await screen.findByText("First chat");
    fireEvent.click(screen.getByLabelText("New session in Alpha"));
    await screen.findByText("home");
    expect(history.get()).toBe("/");
    expect(localStorage.getItem("bellu.home.project")).toBe("prj_1");
    // A project with sessions still folds from its heading.
    expect(toggle().getAttribute("aria-expanded")).toBe("true");
  });
  it("Add repository opens the Projects page", async () => {
    const { history } = mount("/");
    await screen.findByText("First chat");
    fireEvent.click(screen.getByLabelText("Add repository"));
    await screen.findByText("projects page");
    expect(history.get()).toBe("/projects");
  });
  it("does not open the Security group on Findings", async () => {
    mount("/security/findings");
    await screen.findByText("First chat");
    expect(screen.getByRole("button", { name: "Security" }).getAttribute("aria-expanded")).toBe("false");
  });
  it("loads the sessions of every project", async () => {
    const { list } = mount("/");
    await screen.findByText("First chat");
    expect(list).toHaveBeenCalledWith({ all: true });
  });
});
