import { RequestError } from "@bellucode/client";
import { MemoryRouter, Route } from "@solidjs/router";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppEventsProvider, type BelluClient } from "../src/events/provider";
import { ScannersPage } from "../src/scanners/page";
import { ShellDataProvider } from "../src/shell/shell-data";

afterEach(() => {
  cleanup();
  localStorage.clear();
});

const project = (id: string, name: string, root: string) => ({
  id,
  name,
  root,
  color: "",
  current: false,
  git: true,
  last_used: 0,
  time_created: 1,
});
const root = (path: string, over: Record<string, unknown> = {}) => ({ path, status: "succeeded", engines: [], ...over });
const failure = (kind: "not_found" | "network", status: number) =>
  new RequestError(kind, "scans.roots", status, { error: { code: kind, message: "x", retryable: false } });

const CVE = { dbInstalled: true, dataAgeHours: 3, stale: false, staleLimitHours: 48 };

function mount(
  over: Record<string, unknown> = {},
  projects = [project("p1", "Shop", "/code/shop"), project("p2", "Api", "/code/api")],
  vuln: { source(): Promise<{ kind: string; label: string }> } = { source: async () => ({ kind: "hosted", label: "Bellu Intel" }) },
) {
  const api = {
    scanners: vi.fn(async () => ({ items: [{ name: "bellu-scan", kind: "scanner", version: "1.2.3", license: "MIT" }] })),
    roots: vi.fn(async () => ({ items: [root("/code/api"), root("/env/extra")] })),
    startProject: vi.fn(async () => ({ scanId: "scan_1" })),
    cveStatus: vi.fn(async () => CVE),
    ...over,
  };
  const client = {
    subscribe: () => () => {},
    session: { list: async () => ({ data: [] }) },
    project: { list: async () => ({ data: projects }) },
  } as unknown as BelluClient;
  render(() => (
    <AppEventsProvider client={client}>
      <ShellDataProvider>
        <MemoryRouter>
          <Route path="/" component={() => <ScannersPage api={api as never} vulnApi={vuln} listen={() => () => {}} />} />
        </MemoryRouter>
      </ShellDataProvider>
    </AppEventsProvider>
  ));
  return api;
}

describe("Scanners page rows", () => {
  it("lists projects in order, then unmatched roots under Other folders", async () => {
    mount();
    await waitFor(() => expect(document.querySelectorAll("[data-row]")).toHaveLength(3));
    const rows = [...document.querySelectorAll("[data-row]")].map((el) => el.getAttribute("data-row"));
    expect(rows).toEqual(["/code/shop", "/code/api", "/env/extra"]);
    const other = screen.getByRole("region", { name: "Other folders" });
    expect(other.querySelector('[data-row="/env/extra"]')).not.toBeNull();
    expect(screen.getByText("Never scanned")).toBeTruthy();
    expect(screen.queryByText("1.2.3")).toBeNull();
  });

  it("starts a scan of one row with its default engines", async () => {
    const api = mount();
    await waitFor(() => expect(document.querySelectorAll("[data-row]")).toHaveLength(3));
    const row = document.querySelector('[data-row="/code/shop"]') as HTMLElement;
    fireEvent.click(within(row).getByText("Scan").closest("button") as HTMLElement);
    await waitFor(() => expect(api.startProject).toHaveBeenCalledWith(expect.objectContaining({ directory: "/code/shop" })));
  });

  it("expands a row in place, opens its details from the Details button, then closes the dock", async () => {
    mount();
    await waitFor(() => expect(document.querySelectorAll("[data-row]")).toHaveLength(3));
    expect(screen.queryByRole("complementary", { name: "Scan details" })).toBeNull();
    const row = document.querySelector('[data-row="/code/api"]') as HTMLElement;
    // Expanding a row shows its engines in place and leaves the dock closed.
    fireEvent.click(screen.getByRole("button", { name: "Show engines of Api" }));
    expect(within(row).getByRole("list", { name: "Scan engines" })).toBeTruthy();
    expect(screen.queryByRole("complementary", { name: "Scan details" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Details of Api" }));
    const dock = await screen.findByRole("complementary", { name: "Scan details" });
    expect(within(dock).getByRole("heading", { name: "Api" })).toBeTruthy();
    expect(within(dock).getByText("/code/api")).toBeTruthy();
    expect(within(dock).getByRole("tab", { name: "Overview" }).getAttribute("aria-selected")).toBe("true");
    expect(row.getAttribute("data-active")).toBe("true");
    fireEvent.click(within(dock).getByRole("button", { name: "Close details" }));
    await waitFor(() => expect(screen.queryByRole("complementary", { name: "Scan details" })).toBeNull());
  });
  it("opens the dock on the log when a scan starts from a row", async () => {
    mount();
    await waitFor(() => expect(document.querySelectorAll("[data-row]")).toHaveLength(3));
    const row = document.querySelector('[data-row="/code/shop"]') as HTMLElement;
    fireEvent.click(within(row).getByText("Scan").closest("button") as HTMLElement);
    const dock = await screen.findByRole("complementary", { name: "Scan details" });
    expect(within(dock).getByRole("tab", { name: /Log/ }).getAttribute("aria-selected")).toBe("true");
  });
});
describe("Scanners page states", () => {
  it("shows a loading status while both lists are empty", async () => {
    mount({ roots: () => new Promise(() => {}), scanners: () => new Promise(() => {}) }, []);
    expect((await screen.findByText("Loading scanners")).getAttribute("role")).toBe("status");
  });

  it("shows the error with a retry that reloads the roots and the CVE status", async () => {
    let calls = 0;
    const api = mount({
      roots: vi.fn(async () => {
        if (++calls === 1) throw failure("network", 0);
        return { items: [root("/code/api")] };
      }),
    });
    const retry = await screen.findByRole("button", { name: "Retry" });
    expect(api.cveStatus).toHaveBeenCalledTimes(1);
    fireEvent.click(retry);
    await waitFor(() => expect(api.roots).toHaveBeenCalledTimes(2));
    expect(api.cveStatus).toHaveBeenCalledTimes(2);
    await waitFor(() => expect(screen.queryByRole("button", { name: "Retry" })).toBeNull());
    expect(document.querySelector('[data-row="/code/api"]')).not.toBeNull();
  });

  it("says scanners are unavailable on a 404, with no retry", async () => {
    mount({ roots: async () => { throw failure("not_found", 404); }, scanners: async () => { throw failure("not_found", 404); } });
    expect(await screen.findByText("Scanners are not available on this server.")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Retry" })).toBeNull();
    expect(document.querySelector("[data-row]")).toBeNull();
  });
});

describe("Scanners page CVE status", () => {
  it("shows the CVE line once on load", async () => {
    const api = mount();
    expect(await screen.findByText("CVE data is current (3 h old)")).toBeTruthy();
    expect(api.cveStatus).toHaveBeenCalledTimes(1);
  });

  it("shows the Basic label on the basic source, with no sign-in banner and no database text", async () => {
    mount({ cveStatus: async () => ({ ...CVE, dbInstalled: false }) }, undefined, { source: async () => ({ kind: "basic", label: "Basic · OSV" }) });
    expect(await screen.findByText("Basic · OSV")).toBeTruthy();
    // Signing in is offered on the new-session page, so this page carries no strip of its own.
    expect(document.querySelector("[data-part='basic-banner'], [data-part='basic-strip'], [data-part='intel']")).toBeNull();
    expect(screen.queryByRole("button", { name: /Sign in/ })).toBeNull();
    expect(screen.queryByText(/No CVE database installed/)).toBeNull();
  });
  it("hides the Basic label and banner on the hosted source", async () => {
    mount({}, undefined, { source: async () => ({ kind: "hosted", label: "Bellu Intel" }) });
    await screen.findByText("CVE data is current (3 h old)");
    expect(document.querySelector("[data-part='basic-banner']")).toBeNull();
    expect(screen.queryByText("Basic · OSV")).toBeNull();
  });
  it("notes that the status is unavailable when the request fails", async () => {
    mount({ cveStatus: async () => { throw new Error("down"); } });
    expect(await screen.findByText("CVE data status is unavailable")).toBeTruthy();
  });
});
describe("Scanners page bellu-scan status", () => {
  it("shows no scan engine table when bellu-scan is available", async () => {
    mount({
      scanners: async () => ({
        items: [{ name: "bellu-scan", kind: "secret", version: "1.2.3", license: "MIT" }],
        belluScan: { available: true, searched: [], setting: "scanner.bellu_scan_path" },
      }),
    });
    await waitFor(() => expect(document.querySelectorAll("[data-row]").length).toBeGreaterThan(0));
    expect(screen.queryByRole("table", { name: "Scanners" })).toBeNull();
    expect(screen.queryByRole("region", { name: "bellu-scan not found" })).toBeNull();
  });
  it("shows the not-found state with the searched locations and no table", async () => {
    mount({
      scanners: async () => ({
        items: [],
        belluScan: { available: false, searched: ["/opt/bellu/bellu-scan", "/data/bin/bellu-scan"], setting: "scanner.bellu_scan_path" },
      }),
    });
    const panel = await screen.findByRole("region", { name: "bellu-scan not found" });
    expect(within(panel).getByText("/opt/bellu/bellu-scan")).toBeTruthy();
    expect(within(panel).getByText("/data/bin/bellu-scan")).toBeTruthy();
    expect(within(panel).getByText("scanner.bellu_scan_path")).toBeTruthy();
    expect(screen.queryByRole("table")).toBeNull();
    expect(screen.queryByRole("region", { name: "Scan engines" })).toBeNull();
  });
});
