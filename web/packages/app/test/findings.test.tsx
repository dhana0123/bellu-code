import { MemoryRouter, Route } from "@solidjs/router";
import { cleanup, render, screen, waitFor, fireEvent, within } from "@solidjs/testing-library";
import fc from "fast-check";
import { afterEach, describe, expect, it } from "vitest";
import {
  ecosystemCounts,
  EMPTY_FILTERS,
  filterRows,
  filtersFromQuery,
  filtersToQuery,
  listQuery,
  queryObject,
  SEVERITIES,
  STATUSES,
  type Filters,
  type Finding,
} from "../src/findings/store";
import { listedRows } from "../src/findings/listed";
import { FindingsPage } from "../src/findings/page";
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
  assetId: "proj-a",
  source: "scan",
  firstSeen: "2024-01-01T00:00:00Z",
  lastSeen: "2024-01-01T00:00:00Z",
  occurrences: 1,
  evidence: [{ kind: "package", ref: "pkg:npm/lodash@4.0.0" }],
  ...over,
});

describe("findings store", () => {
  it("round-trips filters through the URL query", () => {
    const arbFilters = fc.record({
      search: fc.string(),
      severity: fc.constantFrom<Filters["severity"]>("all", ...SEVERITIES),
      status: fc.constantFrom<Filters["status"]>("all", ...STATUSES),
      purl: fc.string(),
      ecosystem: fc.string(),
      asset: fc.string(),
      type: fc.string(),
      category: fc.string(),
      source: fc.string(),
      file: fc.string(),
      sort: fc.constantFrom<Filters["sort"]>("", "severity", "-risk_score", "first_seen", "-last_seen"),
    });
    fc.assert(fc.property(arbFilters, (f) => {
        expect(filtersFromQuery(filtersToQuery(f))).toEqual(f);
      }));
  });

  it("sends only server-side filters, repeating nothing for defaults", () => {
    expect(listQuery(EMPTY_FILTERS)).toBe("sort=-last_seen&limit=500");
    const q = listQuery({ ...EMPTY_FILTERS, severity: "high", asset: "a" }, "c1");
    expect(queryObject(q)).toEqual({ severity: ["high"], asset: ["a"], sort: ["-last_seen"], limit: ["500"], cursor: ["c1"] });
  });

  it("filters loaded rows by ecosystem, purl and search", () => {
    const rows = [finding(), finding({ id: "f2", title: "Leak", evidence: [{ kind: "package", ref: "pkg:golang/x/y@1" }] })];
    expect(filterRows(rows, { ...EMPTY_FILTERS, ecosystem: "golang" }).map((r) => r.id)).toEqual(["f2"]);
    expect(filterRows(rows, { ...EMPTY_FILTERS, purl: "pkg:npm/lodash@4.0.0" }).map((r) => r.id)).toEqual(["f1"]);
    expect(filterRows(rows, { ...EMPTY_FILTERS, search: "LEAK" }).map((r) => r.id)).toEqual(["f2"]);
    expect(ecosystemCounts(rows)).toEqual([
      { key: "golang", count: 1 },
      { key: "npm", count: 1 },
    ]);
  });

  it("hides info rows unless the Info filter is on", () => {
    const rows = [finding(), finding({ id: "i", severity: "info" })];
    expect(listedRows(rows, "all")).toHaveLength(1);
    expect(listedRows(rows, "info")).toHaveLength(2);
  });
});

describe("FindingsPage", () => {
  it("loads rows with the URL filters and shows counts and badges", async () => {
    const queries: string[] = [];
    const fetcher = async (query: string) => {
      queries.push(query);
      return { items: [finding(), finding({ id: "f2", title: "Other", severity: "critical" })], truncated: false };
    };
    render(() => (
      <MemoryRouter>
        <Route path="/" component={() => <FindingsPage fetcher={fetcher} />} />
      </MemoryRouter>
    ));
    await waitFor(() => expect(screen.getByText("Prototype pollution")).toBeTruthy());
    expect(queries[0]).toBe("sort=-last_seen&limit=500");
    expect(screen.getByText("Other")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Filter" }));
    expect(await screen.findByRole("button", { name: /npm \(2\)/ })).toBeTruthy();
  });

  it("groups rows by status with severity, short id, tag, location and age", async () => {
    const fetcher = async () => ({
      items: [
        finding({ severity: "critical", category: "injection", evidence: [{ kind: "file", ref: "src/a.ts", line: 3 }] }),
        finding({ id: "fnd_9a8b7c6d", title: "Fixed one", status: "resolved" }),
      ],
      truncated: false,
    });
    render(() => (
      <MemoryRouter>
        <Route path="/" component={() => <FindingsPage fetcher={fetcher} />} />
      </MemoryRouter>
    ));
    await waitFor(() => expect(screen.getByText("Prototype pollution")).toBeTruthy());
    const groups = [...document.querySelectorAll("[data-slot=findings-list] section[data-group]")].map((el) => el.getAttribute("data-group"));
    expect(groups).toEqual(["open", "resolved"]);
    const open = screen.getByRole("region", { name: "Open" });
    expect(within(open).getByRole("img", { name: "Critical" })).toBeTruthy();
    expect(within(open).getByText("src/a.ts:3")).toBeTruthy();
    expect(within(open).getByText("injection")).toBeTruthy();
    expect(screen.getByText("F-9A8B7C")).toBeTruthy();
    const header = within(open).getByRole("button", { name: /Open/ });
    expect(header.getAttribute("aria-expanded")).toBe("true");
    fireEvent.click(header);
    expect(header.getAttribute("aria-expanded")).toBe("false");
    expect(screen.queryByText("Prototype pollution")).toBeNull();
    expect(screen.getByText("Fixed one")).toBeTruthy();
  });
  it("shows skeleton rows while loading and an empty state after", async () => {
    let done!: (v: { items: Finding[]; truncated: boolean }) => void;
    const fetcher = () => new Promise<{ items: Finding[]; truncated: boolean }>((r) => (done = r));
    render(() => (
      <MemoryRouter>
        <Route path="/" component={() => <FindingsPage fetcher={fetcher} />} />
      </MemoryRouter>
    ));
    await waitFor(() => expect(document.querySelector('[data-slot="skeleton"]')).not.toBeNull());
    done({ items: [], truncated: false });
    await waitFor(() => expect(screen.getByText("No findings yet. Run a scan to find issues.")).toBeTruthy());
  });
  it("shows an unavailable banner on a 404", async () => {
    const { RequestError } = await import("@bellucode/client");
    const fetcher = async () => {
      throw new RequestError("not_found", "x", 404, { error: { code: "nf", message: "off", retryable: false } });
    };
    render(() => (
      <MemoryRouter>
        <Route path="/" component={() => <FindingsPage fetcher={fetcher} />} />
      </MemoryRouter>
    ));
    await waitFor(() => expect(screen.getByText("Findings are not available on this server.")).toBeTruthy());
  });
});
