import { createMemoryHistory, MemoryRouter, Route } from "@solidjs/router";
import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { FindingsPage } from "../src/findings/page";
import type { Finding, PageFetcher } from "../src/findings/store";
import type { SwitcherProject } from "../src/findings/project-options";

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
  evidence: [{ kind: "package", ref: "pkg:npm/lodash@4.0.0" }],
  ...over,
});

const project: SwitcherProject = { key: "p1", name: "Alpha", hue: "blue" as SwitcherProject["hue"], root: "/work/alpha" };
const flush = () => new Promise((r) => setTimeout(r, 0));

function mount(history = createMemoryHistory()) {
  const queries: string[] = [];
  const fetcher: PageFetcher = async (query) => {
    queries.push(query);
    return { items: [finding()], truncated: false };
  };
  render(() => (
    <MemoryRouter history={history}>
      <Route
        path="/"
        component={() => (
          <FindingsPage
            fetcher={fetcher}
            projects={() => [project]}
            scans={{ roots: async () => ({ items: [{ path: "/work/alpha", assetId: "asset-1" }] }) as never }}
          />
        )}
      />
    </MemoryRouter>
  ));
  return { history, queries };
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("FindingsPage assembly", () => {
  it("selecting a project sets the asset filter", async () => {
    const { history, queries } = mount();
    await waitFor(() => expect(screen.getByText("Prototype pollution")).toBeTruthy());
    const trigger = document.querySelector<HTMLElement>('[data-slot="project-switcher"]')!;
    fireEvent.keyDown(trigger, { key: "Enter" });
    const item = await waitFor(() => {
      const el = document.querySelector<HTMLElement>('[data-project="p1"]');
      expect(el).not.toBeNull();
      // The option is enabled once the scan roots have loaded.
      expect(el!.hasAttribute("data-disabled")).toBe(false);
      return el!;
    });
    fireEvent.keyDown(item, { key: "Enter" });
    fireEvent.keyUp(item, { key: "Enter" });
    await waitFor(() => expect(history.get()).toContain("asset=asset-1"));
    await waitFor(() => expect(queries.some((q) => q.includes("asset=asset-1"))).toBe(true));
  });

  it("closing the dock clears the id and focuses the row", async () => {
    const history = createMemoryHistory();
    history.set({ value: "/?item=f1", replace: true });
    mount(history);
    const close = await screen.findByLabelText("Close details");
    const row = document.querySelector<HTMLElement>('[data-finding="f1"]')!;
    fireEvent.click(close);
    await flush();
    expect(history.get()).not.toContain("item=");
    expect(document.activeElement).toBe(row);
  });

  it("Escape in the dock closes it", async () => {
    const history = createMemoryHistory();
    history.set({ value: "/?item=f1", replace: true });
    mount(history);
    const dock = await waitFor(() => {
      const el = document.querySelector<HTMLElement>('[data-region="dock"]');
      expect(el).not.toBeNull();
      return el!;
    });
    fireEvent.keyDown(dock, { key: "Escape" });
    await flush();
    expect(history.get()).not.toContain("item=");
    expect(document.querySelector('[data-region="dock"]')).toBeNull();
  });

  it("lays the dock out as a drawer below the breakpoint", async () => {
    vi.stubGlobal("matchMedia", () => ({
      matches: false,
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
    }));
    const history = createMemoryHistory();
    history.set({ value: "/?item=f1", replace: true });
    mount(history);
    await waitFor(() => expect(document.querySelector('[data-region="dock"]')).not.toBeNull());
    expect(document.querySelector('[data-component="list-dock"]')?.getAttribute("data-layout")).toBe("drawer");
  });
});
