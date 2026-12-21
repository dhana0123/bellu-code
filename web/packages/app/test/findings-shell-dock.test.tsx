import { createMemoryHistory, MemoryRouter, Route } from "@solidjs/router";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@solidjs/testing-library";
import { ThemeProvider } from "@bellucode/ui";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../src/events/provider";
import { FindingsPage } from "../src/findings/page";
import type { Finding } from "../src/findings/store";
import { Shell } from "../src/shell/shell";

afterEach(() => {
  cleanup();
  localStorage.clear();
});

const finding = (over: Partial<Finding> = {}): Finding => ({
  id: "f1",
  ruleId: "r1",
  title: "Prototype pollution",
  description: "Bad merge.",
  category: "vulnerabilities",
  type: "vulnerability",
  severity: "high",
  status: "open",
  assetId: "asset-1",
  source: "scan",
  firstSeen: "2024-01-01T00:00:00Z",
  lastSeen: "2024-01-01T00:00:00Z",
  occurrences: 1,
  evidence: [],
  ...over,
});

function mount(history = createMemoryHistory()) {
  const client = {
    subscribe: vi.fn(() => () => {}),
    session: { list: vi.fn(async () => ({ data: [] })) },
    project: { list: vi.fn(async () => ({ data: [] })) },
  } as unknown as BelluClient;
  const api = {
    get: vi.fn(async (id: string) => ({ ...finding({ id }), events: [] })),
    list: vi.fn(),
    setStatus: vi.fn(),
    source: vi.fn(async () => ({
      path: "src/app/merge.ts",
      firstLine: 1,
      startLine: 3,
      endLine: 4,
      lines: ["const a = 1;", "const b = 2;", "merge(a, input);", "return a;", "// end"],
      truncated: false,
    })),
  };
  render(() => (
    <ThemeProvider>
      <AppEventsProvider client={client}>
        <MemoryRouter root={Shell} history={history}>
          <Route
            path="/security/findings"
            component={() => (
              <FindingsPage
                fetcher={async () => ({
                  items: [
                    finding({ evidence: [{ kind: "file", ref: "src/app/merge.ts", line: 3 }] }),
                    finding({ id: "f2", title: "Second" }),
                  ],
                  truncated: false,
                })}
                api={api as never}
                scans={{ roots: async () => ({ items: [] }) as never }}
              />
            )}
          />
        </MemoryRouter>
      </AppEventsProvider>
    </ThemeProvider>
  ));
  return history;
}

describe("Findings in the shell", () => {
  it("hides the IDE, More and Open tools buttons in the top bar", async () => {
    const history = createMemoryHistory();
    history.set({ value: "/security/findings", replace: true });
    mount(history);
    await screen.findByText("Prototype pollution");
    // With the sidebar open the bar would be empty, so the page starts directly with its content.
    expect(document.querySelector('[data-titlebar="main"]')).toBeNull();
    expect(screen.queryByText("IDE")).toBeNull();
    expect(screen.queryByLabelText("More")).toBeNull();
    expect(screen.queryByLabelText("Open tools")).toBeNull();
    // No visible title; one heading for screen readers.
    const headings = screen.getAllByRole("heading", { name: "Findings" });
    expect(headings).toHaveLength(1);
    expect(headings[0]!.className).toContain("sr-only");
  });

  it("opens the finding in the session right dock and clears the selection when the dock closes", async () => {
    const history = createMemoryHistory();
    history.set({ value: "/security/findings", replace: true });
    mount(history);
    fireEvent.click(await screen.findByText("Prototype pollution"));
    const dock = await screen.findByRole("complementary", { name: "Tools" });
    await waitFor(() => expect(dock.querySelector("[data-dock-title]")?.textContent).toBe("Prototype pollution"));
    expect(history.get()).toContain("item=f1");
    expect(document.querySelector('[data-finding="f1"]')!.getAttribute("data-selected")).toBe("true");
    expect(within(dock).queryByLabelText("All tools")).toBeNull();

    fireEvent.click(screen.getByText("Second"));
    await waitFor(() => expect(dock.querySelector("[data-dock-title]")?.textContent).toBe("Second"));
    expect(history.get()).toContain("item=f2");

    fireEvent.click(within(dock).getByLabelText("Close tools"));
    await waitFor(() => expect(screen.queryByRole("complementary", { name: "Tools" })).toBeNull());
    await waitFor(() => expect(history.get()).not.toContain("item="));
  });

  it("opens the whole file in a second dock tab with the finding's lines marked", async () => {
    const history = createMemoryHistory();
    history.set({ value: "/security/findings", replace: true });
    mount(history);
    fireEvent.click(await screen.findByText("Prototype pollution"));
    const dock = await screen.findByRole("complementary", { name: "Tools" });
    fireEvent.click(await within(dock).findByRole("button", { name: "src/app/merge.ts:3" }));
    const tabs = await within(dock).findAllByRole("tab");
    expect(tabs.map((t) => t.textContent)).toEqual(["Prototype pollution", "merge.ts:3"]);
    expect(tabs[1]!.getAttribute("aria-selected")).toBe("true");
    await waitFor(() => expect(dock.querySelectorAll("[data-code-view] [data-line]")).toHaveLength(5));
    expect([...dock.querySelectorAll("[data-marked]")].map((n) => n.getAttribute("data-line"))).toEqual(["3", "4"]);
    expect(within(dock).getByRole("navigation", { name: "File path" }).textContent).toContain("merge.ts");

    // Back to the finding tab, then a new finding drops the old file tab.
    fireEvent.click(tabs[0]!);
    await waitFor(() => expect(within(dock).getAllByRole("tab")[0]!.getAttribute("aria-selected")).toBe("true"));
    fireEvent.click(screen.getByText("Second"));
    await waitFor(() => expect(within(dock).getAllByRole("tab").map((t) => t.textContent)).toEqual(["Second"]));

    // Closing the last tab closes the dock and clears the selection.
    fireEvent.click(within(dock).getByLabelText("Close Second"));
    await waitFor(() => expect(screen.queryByRole("complementary", { name: "Tools" })).toBeNull());
    await waitFor(() => expect(history.get()).not.toContain("item="));
  });

  it("reopens the dock from a shared link", async () => {
    const history = createMemoryHistory();
    history.set({ value: "/security/findings?item=f2", replace: true });
    mount(history);
    const dock = await screen.findByRole("complementary", { name: "Tools" });
    await waitFor(() => expect(dock.querySelector("[data-dock-title]")?.textContent).toBe("Second"));
  });
});
