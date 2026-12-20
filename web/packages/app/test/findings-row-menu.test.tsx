import { MemoryRouter, Route } from "@solidjs/router";
import { cleanup, fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { barParts, overviewOf } from "../src/findings/overview";
import { FindingsPage } from "../src/findings/page";
import type { ProjectOption } from "../src/findings/project-options";
import type { Finding } from "../src/findings/store";

afterEach(cleanup);

const finding = (over: Partial<Finding> = {}): Finding => ({
  id: "f1",
  ruleId: "r1",
  title: "Prototype pollution",
  description: "",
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

describe("finding row menu", () => {
  it("opens on right click with Fix, View, Ignore and Close, and Close sets the status", async () => {
    const setStatus = vi.fn(async (id: string, body: { status: string }) => ({ ...finding({ id }), status: body.status, events: [] }));
    const api = { get: vi.fn(), list: vi.fn(), setStatus, source: vi.fn() };
    render(() => (
      <MemoryRouter>
        <Route path="/" component={() => <FindingsPage fetcher={async () => ({ items: [finding()], truncated: false })} api={api as never} />} />
      </MemoryRouter>
    ));
    const row = await waitFor(() => {
      const el = document.querySelector<HTMLElement>('[data-finding="f1"]');
      expect(el).not.toBeNull();
      return el!;
    });
    fireEvent.contextMenu(row, { clientX: 20, clientY: 20 });
    const menu = await screen.findByRole("menu");
    expect([...menu.querySelectorAll('[role="menuitem"]')].map((i) => i.textContent)).toEqual([
      "Fix with Bellu Code",
      "View",
      "Ignore",
      "Close",
    ]);
    const close = screen.getByRole("menuitem", { name: "Close" });
    fireEvent.keyDown(close, { key: "Enter" });
    fireEvent.keyUp(close, { key: "Enter" });
    await waitFor(() => expect(setStatus).toHaveBeenCalledWith("f1", { status: "resolved" }));
  });
});

describe("overview", () => {
  const options: ProjectOption[] = [{ key: "p1", name: "Alpha", hue: "blue" as ProjectOption["hue"], assetId: "asset-1", disabled: false }];
  it("counts by severity and by project, most findings first, with unknown assets by id", () => {
    const rows = [
      finding({ id: "a", severity: "critical" }),
      finding({ id: "b", severity: "high" }),
      finding({ id: "c", severity: "low", assetId: "asset-2" }),
      finding({ id: "d", severity: "high" }),
    ];
    const data = overviewOf(rows, options);
    expect(data.total).toBe(4);
    expect(data.counts).toEqual({ critical: 1, high: 2, medium: 0, low: 1, info: 0 });
    expect(data.projects.map((p) => [p.name, p.total])).toEqual([
      ["Alpha", 3],
      ["asset-2", 1],
    ]);
  });
  it("splits a bar into consecutive parts that fill it", () => {
    const parts = barParts({ critical: 1, high: 0, medium: 1, low: 2, info: 0 }, 4);
    expect(parts.map((p) => p.severity)).toEqual(["critical", "medium", "low"]);
    expect(parts.map((p) => p.x)).toEqual([0, 25, 50]);
    expect(parts.reduce((sum, p) => sum + p.width, 0)).toBe(100);
    expect(barParts({ critical: 0, high: 0, medium: 0, low: 0, info: 0 }, 0)).toEqual([]);
  });
});
