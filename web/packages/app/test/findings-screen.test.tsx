import { createMemoryHistory, MemoryRouter, Route } from "@solidjs/router";
import { fireEvent, render, screen, waitFor } from "@solidjs/testing-library";
import fc from "fast-check";
import { afterEach, describe, expect, it } from "vitest";
import { cleanup } from "@solidjs/testing-library";
import { FindingsPage } from "../src/findings/page";
import {
  createFindingsStore,
  EMPTY_FILTERS,
  filtersFromQuery,
  filtersToQuery,
  type Filters,
  SEVERITIES,
  STATUSES,
  type Finding,
  type PageFetcher,
} from "../src/findings/store";

const finding = (over: Partial<Finding> = {}): Finding => ({
  id: "f1",
  ruleId: "r1",
  title: "Prototype pollution",
  description: "",
  category: "vulnerabilities",
  type: "vulnerability",
  severity: "high",
  status: "open",
  assetId: "proj-a",
  source: "scan",
  firstSeen: "2024-01-01T00:00:00Z",
  lastSeen: "2024-01-01T00:00:00Z",
  occurrences: 1,
  evidence: [{ kind: "package", ref: "pkg:npm/lodash@4.0.0" }],
  ...over,
});

afterEach(cleanup);

const mount = (fetcher: PageFetcher) =>
  render(() => (
    <MemoryRouter>
      <Route path="/" component={() => <FindingsPage fetcher={fetcher} />} />
    </MemoryRouter>
  ));

describe("filter query parsing", () => {
  it("falls back to defaults for unknown severity and status", () => {
    expect(filtersFromQuery({ severity: "bogus", status: "nope" })).toEqual(EMPTY_FILTERS);
  });
  it("reads the first value of a repeated parameter", () => {
    expect(filtersFromQuery({ severity: ["low", "high"], q: ["a", "b"] })).toMatchObject({ severity: "low", search: "a" });
  });
  it("omits default values from the URL", () => {
    expect(filtersToQuery(EMPTY_FILTERS)).toEqual({
      q: undefined,
      severity: undefined,
      status: undefined,
      purl: undefined,
      ecosystem: undefined,
      asset: undefined,
      type: undefined,
      category: undefined,
      source: undefined,
      file: undefined,
      sort: undefined,
    });
  });
  it("round-trips any filter set, including purls with reserved characters", () => {
    fc.assert(
      fc.property(
        fc.record({
          search: fc.string(),
          severity: fc.constantFrom<"all" | (typeof SEVERITIES)[number]>("all", ...SEVERITIES),
          status: fc.constantFrom<"all" | (typeof STATUSES)[number]>("all", ...STATUSES),
          purl: fc.stringMatching(/^pkg:[a-z]+\/[@%/a-z0-9.?&=#-]*$/),
          ecosystem: fc.string(),
          asset: fc.string(),
          type: fc.string(),
          category: fc.string(),
          source: fc.string(),
          file: fc.string(),
          sort: fc.constantFrom<Filters["sort"]>("", "severity", "-risk_score", "first_seen", "-last_seen"),
        }),
        (f) => {
          const qs = new URLSearchParams(Object.entries(filtersToQuery(f)).flatMap(([k, v]) => (v === undefined ? [] : [[k, v]])));
          expect(filtersFromQuery(Object.fromEntries(qs))).toEqual(f);
        },
      ),
    );
  });
});

describe("FindingsPage dock", () => {
  it("opens the dock with the finding details when a row is selected", async () => {
    mount(async () => ({ items: [finding(), finding({ id: "f2", title: "Other" })], truncated: false }));
    await waitFor(() => expect(screen.getByText("Other")).toBeTruthy());
    expect(document.querySelector('[data-component="findings-dock"]')).toBeNull();
    fireEvent.click(screen.getByText("Other"));
    await waitFor(() => expect(document.querySelector('[data-component="findings-dock"]')).not.toBeNull());
    expect(document.querySelector('[data-finding="f2"]')?.getAttribute("data-selected")).toBe("true");
    expect(document.querySelector('[data-finding="f1"]')?.getAttribute("data-selected")).toBeNull();
  });

  it("shows description, monospace evidence and the Fix, Ignore and Close actions, and switches to the file tab", async () => {
    const withFile = finding({
      id: "f3",
      title: "SQL injection",
      description: "User input reaches a query.",
      evidence: [{ kind: "file", ref: "src/db.ts", line: 12, excerpt: "query(input)" }],
    });
    mount(async () => ({ items: [withFile], truncated: false }));
    await waitFor(() => expect(screen.getByText("SQL injection")).toBeTruthy());
    fireEvent.click(screen.getByText("SQL injection"));
    await waitFor(() => expect(screen.getByText("User input reaches a query.")).toBeTruthy());
    expect(screen.getByRole("button", { name: "Fix" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Ignore" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Close" })).toBeTruthy();
    expect(document.querySelector("pre")?.textContent).toBe("query(input)");
    fireEvent.click(screen.getByRole("tab", { name: "File" }));
    await waitFor(() => expect(document.querySelector('[data-slot="file-excerpt"]')).not.toBeNull());
  });
});

describe("load errors", () => {
  it("keeps loaded rows when loading more fails", async () => {
    const calls: string[] = [];
    const fetcher: PageFetcher = async (query) => {
      calls.push(query);
      if (calls.length === 1) return { items: [finding()], nextCursor: "c1", truncated: false };
      throw new Error("boom");
    };
    const store = createFindingsStore(fetcher);
    await store.load(EMPTY_FILTERS);
    await store.more(EMPTY_FILTERS);
    expect(store.rows().map((r) => r.id)).toEqual(["f1"]);
    expect(store.failure()).toBe("error");
    expect(store.message()).toBe("boom");
    expect(store.hasMore()).toBe(true);
    expect(calls[1]).toContain("cursor=c1");
  });

  it("clears rows when a fresh load fails, then recovers on retry", async () => {
    let fail = true;
    const store = createFindingsStore(async () => {
      if (fail) throw new Error("down");
      return { items: [finding()], truncated: false };
    });
    await store.load(EMPTY_FILTERS);
    expect(store.rows()).toEqual([]);
    expect(store.failure()).toBe("error");
    fail = false;
    await store.load(EMPTY_FILTERS);
    expect(store.failure()).toBeUndefined();
    expect(store.rows()).toHaveLength(1);
  });

  it("shows the error and keeps the list on screen when Load more fails", async () => {
    let n = 0;
    mount(async () => {
      if (++n === 1) return { items: [finding()], nextCursor: "c1", truncated: false };
      throw new Error("page two failed");
    });
    await waitFor(() => expect(screen.getByText("Prototype pollution")).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: "Load more" }));
    await waitFor(() => expect(screen.getByText("page two failed")).toBeTruthy());
    expect(document.querySelectorAll('[data-finding="f1"]')).toHaveLength(1);
  });
});

const filteredHistory = () => {
  const history = createMemoryHistory();
  history.set({ value: "/?severity=high" });
  return history;
};
describe("list states", () => {
  it("sends type, category, source and sort to the server", async () => {
    const calls: string[] = [];
    const store = createFindingsStore(async (q) => {
      calls.push(q);
      return { items: [], truncated: false };
    });
    await store.load({ ...EMPTY_FILTERS, type: "secret", category: "secrets", source: "scan", sort: "-risk_score" });
    const params = new URLSearchParams(calls[0]);
    expect([params.get("type"), params.get("category"), params.get("source"), params.get("sort")]).toEqual([
      "secret",
      "secrets",
      "scan",
      "-risk_score",
    ]);
  });
  it("tells an empty workspace from an empty filtered result", async () => {
    mount(async () => ({ items: [], truncated: false }));
    await waitFor(() => expect(screen.getByText("No findings yet. Run a scan to find issues.")).toBeTruthy());
    cleanup();
    render(() => (
      <MemoryRouter history={filteredHistory()}>
        <Route path="/" component={() => <FindingsPage fetcher={async () => ({ items: [], truncated: false })} />} />
      </MemoryRouter>
    ));
    await waitFor(() => expect(screen.getByText("No findings match the filters.")).toBeTruthy());
  });
  it("shows Load more and the truncated note", async () => {
    mount(async () => ({ items: [finding()], nextCursor: "c1", truncated: true }));
    await waitFor(() => expect(screen.getByRole("button", { name: "Load more" })).toBeTruthy());
    expect(screen.getByText("The server stopped early, so the list is incomplete.")).toBeTruthy();
  });
});
