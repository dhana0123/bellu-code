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

function mount(path = "/") {
  const sessions = [
    { id: "s1", project_id: "prj_1", title: "First chat", time_updated: 2 },
    { id: "s2", project_id: "prj_1", title: "Second chat", time_updated: 1 },
  ];
  const client = { subscribe: vi.fn(() => () => {}), session: { list: vi.fn(async () => ({ data: sessions })) } } as unknown as BelluClient;
  const history = createMemoryHistory();
  history.set({ value: path });
  render(() => (
    <ThemeProvider>
      <AppEventsProvider client={client}>
        <MemoryRouter root={Shell} history={history}>
          <Route path="/" component={() => <p>home</p>} />
          <Route path="/session/:id" component={() => <p>session</p>} />
        </MemoryRouter>
      </AppEventsProvider>
    </ThemeProvider>
  ));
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
});
