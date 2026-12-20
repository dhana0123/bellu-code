import type { ScanRoot } from "@bellucode/client";
import { MemoryRouter, Route } from "@solidjs/router";
import { cleanup, fireEvent, render, screen } from "@solidjs/testing-library";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { ProjectEntry } from "../shell/logic/projects";
import { ENGINES } from "./engine-logic";
import { ExpandedRow } from "./expanded-row";
import { ProjectRow, type ProjectRowProps } from "./project-row";
import { barValue, findingsHref, relativeTime } from "./scan-item";
import { rowSummary } from "./rows";
import { ScanDock } from "./scan-dock";
import type { RunState } from "./run-state";
afterEach(cleanup);
const project = (over: Partial<ProjectEntry> = {}): ProjectEntry => ({
  key: "p1",
  name: "Alpha",
  hue: "blue",
  lastActivity: 0,
  root: "/work/alpha",
  color: "",
  lastUsed: 0,
  current: false,
  git: true,
  missing: false,
  sessionCount: 0,
  ...over,
});
const scanRoot = (over: Partial<ScanRoot> = {}): ScanRoot => ({
  path: "/work/alpha",
  assetId: "asset-1",
  status: "succeeded",
  autoScan: true,
  endedAt: new Date(Date.now() - 5 * 60_000).toISOString(),
  engines: [],
  ...over,
});
const mount = (over: Partial<ProjectRowProps> = {}) => {
  const props: ProjectRowProps = {
    row: { kind: "project", project: project(), root: scanRoot() },
    engines: ENGINES,
    selected: ["secrets", "iac"],
    onScan: vi.fn(),
    onToggleEngine: vi.fn(),
    onAutoScan: vi.fn(),
    onLogs: vi.fn(),
    ...over,
  };
  render(() => (
    <MemoryRouter>
      <Route path="/" component={() => <ProjectRow {...props} />} />
    </MemoryRouter>
  ));
  return props;
};
const scanButton = () => screen.getByRole("button", { name: "Scan" }) as HTMLButtonElement;
describe("ProjectRow", () => {
  it("disables Scan and shows Folder not found for a missing project", () => {
    mount({ row: { kind: "project", project: project({ missing: true }) } });
    expect(scanButton().disabled).toBe(true);
    expect(screen.getByText("Folder not found")).toBeTruthy();
  });
  it("shows Never scanned and a disabled auto-scan switch without a scan root", () => {
    mount({ row: { kind: "project", project: project() } });
    expect(screen.getByText("Never scanned")).toBeTruthy();
    const sw = screen.getByRole("switch", { name: "Starts when the project is first scanned" }) as HTMLButtonElement;
    expect(sw.disabled).toBe(true);
    expect(sw.getAttribute("aria-checked")).toBe("true");
    expect(scanButton().disabled).toBe(false);
  });
  it("links the findings count and severity chips to the findings page", () => {
    mount({ row: { kind: "project", project: project(), root: scanRoot({ severity: { high: 2, low: 1, medium: 0 } }) } });
    const total = screen.getByText("3 findings").closest("a");
    expect(total?.getAttribute("href")).toBe("/security/findings?asset=asset-1");
    expect(screen.getByLabelText("2 High").closest("a")?.getAttribute("href")).toBe(findingsHref("asset-1"));
    expect(screen.queryByLabelText("0 Medium")).toBeNull();
  });
  it("shows time, partial badge and the error of a failed scan as text", () => {
    mount({
      row: { kind: "project", project: project(), root: scanRoot({ status: "failed", error: "<b>boom</b>", partial: true }) },
    });
    expect(screen.getByText("Failed")).toBeTruthy();
    expect(screen.getByText("5m ago")).toBeTruthy();
    expect(screen.getByText("Partial")).toBeTruthy();
    expect(screen.getByText("<b>boom</b>").tagName).toBe("P");
  });
  it("shows the live percent and disables Scan while running", () => {
    mount({ row: { kind: "project", project: project(), root: scanRoot({ status: "running", percent: 40, endedAt: undefined }) } });
    expect(screen.getByText("40%")).toBeTruthy();
    expect(scanButton().disabled).toBe(true);
  });
  it("disables Scan without a checked engine, while starting, or when unavailable", () => {
    mount({ selected: [] });
    expect(scanButton().disabled).toBe(true);
    cleanup();
    mount({ starting: true });
    expect(scanButton().disabled).toBe(true);
    cleanup();
    mount({ unavailable: true });
    expect(scanButton().disabled).toBe(true);
  });
  it("sends scan and auto-scan events with the project path and shows the row message", () => {
    const props = mount({ message: "The scan queue is full. Try again shortly." });
    expect(screen.getByRole("alert").textContent).toBe("The scan queue is full. Try again shortly.");
    fireEvent.click(scanButton());
    expect(props.onScan).toHaveBeenCalledWith("/work/alpha");
    fireEvent.click(screen.getByRole("switch"));
    expect(props.onAutoScan).toHaveBeenCalledWith("/work/alpha", false);
  });
  it("expands to the progress bar and every engine option, and toggles an engine", () => {
    const props = mount();
    const toggle = screen.getByRole("button", { name: "Show engines of Alpha" });
    expect(toggle.getAttribute("aria-expanded")).toBe("false");
    expect(screen.queryByRole("list", { name: "Scan engines" })).toBeNull();
    fireEvent.click(toggle);
    expect(toggle.getAttribute("aria-expanded")).toBe("true");
    expect(screen.getByRole("progressbar", { name: "Scan progress of Alpha" })).toBeTruthy();
    const engines = screen.getByRole("list", { name: "Scan engines" });
    expect(engines.querySelectorAll("[data-engine]")).toHaveLength(ENGINES.length);
    expect(screen.getByText(/2 of \d+ selected/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Include Code analysis" }));
    expect(props.onToggleEngine).toHaveBeenCalledWith("/work/alpha", "code", true);
  });
  it("opens the logs dock from the Logs button", () => {
    const props = mount();
    fireEvent.click(screen.getByRole("button", { name: "Show engines of Alpha" }));
    fireEvent.click(screen.getByRole("button", { name: "Logs of Alpha" }));
    expect(props.onLogs).toHaveBeenCalledWith("/work/alpha");
  });
  it("shows a slim progress bar on a collapsed running row", () => {
    mount({
      row: { kind: "project", project: project(), root: scanRoot({ status: "running", percent: 20, endedAt: undefined }) },
      run: { started: [], ended: {}, events: [], percent: 55 },
    });
    expect(screen.getByRole("progressbar", { name: "Scan progress of Alpha" }).getAttribute("aria-valuenow")).toBe("55");
  });
  it("marks the row whose logs are open", () => {
    mount({ active: true });
    expect(document.querySelector('[data-row="/work/alpha"]')!.getAttribute("data-active")).toBe("true");
  });
  it("uses the folder name for an unmatched scan root", () => {
    mount({ row: { kind: "folder", root: scanRoot({ path: "/srv/other" }) } });
    expect(screen.getByText("other")).toBeTruthy();
  });
});
describe("barValue", () => {
  it("is indeterminate while queued, the percent while running, full when finished and empty before", () => {
    expect(barValue(rowSummary(scanRoot({ status: "queued" })), undefined)).toBeUndefined();
    expect(barValue(rowSummary(scanRoot({ status: "running", percent: 30 })), undefined)).toBe(30);
    expect(barValue(rowSummary(scanRoot({ status: "running", percent: 30 })), { started: [], ended: {}, events: [], percent: 70 })).toBe(70);
    expect(barValue(rowSummary(scanRoot()), undefined)).toBe(100);
    expect(barValue(rowSummary(undefined), undefined)).toBe(0);
  });
});
describe("ScanDock", () => {
  it("shows the path, progress bar, engine states and the full event log", () => {
    const events = Array.from({ length: 6 }, (_, i) => ({ seq: i, ts: "t", kind: "file", engine: "secrets", file: `f${i}.ts` }));
    render(() => (
      <MemoryRouter>
        <Route
          path="/"
          component={() => (
            <ScanDock
              row={{ kind: "project", project: project(), root: scanRoot({ status: "running", endedAt: undefined }) }}
              engines={ENGINES}
              selected={["secrets"]}
              run={{ started: ["secrets"], ended: {}, events }}
              onScan={vi.fn()}
              onToggleEngine={vi.fn()}
              onAutoScan={vi.fn()}
            />
          )}
        />
      </MemoryRouter>
    ));
    expect(screen.getByRole("heading", { name: "Alpha logs" })).toBeTruthy();
    expect(screen.getByText("/work/alpha")).toBeTruthy();
    expect(screen.getByRole("progressbar", { name: "Scan progress of Alpha" })).toBeTruthy();
    expect(screen.getByRole("log", { name: "Scan events" }).querySelectorAll("li")).toHaveLength(6);
    expect(document.querySelector('[data-engine="secrets"]')!.getAttribute("data-state")).toBe("running");
  });
});
describe("relativeTime", () => {
  it("labels recent times and ignores unreadable ones", () => {
    const now = Date.parse("2024-01-01T12:00:00Z");
    expect(relativeTime("2024-01-01T11:59:50Z", now)).toBe("just now");
    expect(relativeTime("2024-01-01T09:00:00Z", now)).toBe("3h ago");
    expect(relativeTime("nope", now)).toBe("");
  });
});
describe("ExpandedRow", () => {
  it("lists stored engine results with reasons, warnings and the tool lines", () => {
    render(() => (
      <ExpandedRow
        planned={[]}
        root={scanRoot({
          engines: [
            { name: "secrets", status: "ran" },
            { name: "vuln", status: "skipped", reason: "No CVE data installed" },
            { name: "code", status: "failed", reason: "timeout" },
          ],
          warnings: ["Lockfile missing"],
          toolVersion: "1.2.3",
          rulePackVersion: "2024.5",
          dataSource: "bellu-db",
        })}
      />
    ));
    const vuln = document.querySelector('[data-engine="vuln"]')!;
    expect(vuln.getAttribute("data-state")).toBe("skipped");
    expect(vuln.textContent).toContain("No CVE data installed");
    expect(document.querySelector('[data-engine="code"]')!.getAttribute("data-state")).toBe("failed");
    expect(screen.getByText("Lockfile missing")).toBeTruthy();
    expect(screen.getByText("Tool 1.2.3 · Rule pack 2024.5 · Data source bellu-db")).toBeTruthy();
    expect(screen.queryByRole("log")).toBeNull();
  });
  it("shows live engine states and the event log while running", () => {
    const run: RunState = {
      started: ["secrets", "iac"],
      ended: { secrets: "ran" },
      events: [{ seq: 1, ts: "2024-01-01T00:00:00Z", kind: "engine_start", engine: "iac" }],
    };
    render(() => <ExpandedRow planned={["secrets", "iac"]} root={scanRoot({ status: "running" })} run={run} />);
    expect(document.querySelector('[data-engine="secrets"]')!.getAttribute("data-state")).toBe("ran");
    expect(document.querySelector('[data-engine="iac"]')!.getAttribute("data-state")).toBe("running");
    expect(screen.getByRole("log").textContent).toContain("engine_start iac");
  });
  it("shows a placeholder when nothing ran yet", () => {
    render(() => <ExpandedRow planned={[]} />);
    expect(screen.getByText("No engine results yet.")).toBeTruthy();
  });
});
describe("ScanDock without a log", () => {
  it("says log lines appear while a scan runs", () => {
    render(() => (
      <MemoryRouter>
        <Route
          path="/"
          component={() => (
            <ScanDock
              row={{ kind: "project", project: project(), root: scanRoot() }}
              engines={ENGINES}
              selected={[]}
              onScan={vi.fn()}
              onToggleEngine={vi.fn()}
              onAutoScan={vi.fn()}
            />
          )}
        />
      </MemoryRouter>
    ));
    expect(screen.getByText("Log lines appear here while a scan runs.")).toBeTruthy();
  });
});
