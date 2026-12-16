import { createRequester, RequestError } from "@bellucode/client";
import { createSignal } from "solid-js";

export const SEVERITIES = ["critical", "high", "medium", "low", "info"] as const;
export type Severity = (typeof SEVERITIES)[number];
export const STATUSES = ["open", "in_progress", "resolved", "ignored", "accepted_risk"] as const;
export type Status = (typeof STATUSES)[number];

export interface Evidence {
  kind: string;
  ref: string;
  line?: number;
  excerpt?: string;
}

/** Payload of GET /api/experimental/findings items. */
export interface Finding {
  id: string;
  ruleId: string;
  title: string;
  description: string;
  category: string;
  type: string;
  severity: Severity;
  status: Status;
  assetId: string;
  source: string;
  firstSeen: string;
  lastSeen: string;
  occurrences: number;
  riskScore?: number;
  evidence: Evidence[];
}

export interface FindingsPage {
  items: Finding[];
  nextCursor?: string;
  truncated: boolean;
}

export interface Filters {
  search: string;
  severity: Severity | "all";
  status: Status | "all";
  /** A package URL; matches rows with a `package` evidence entry for it. */
  purl: string;
  ecosystem: string;
  /** The project (asset) the list is limited to. */
  asset: string;
}

export const EMPTY_FILTERS: Filters = { search: "", severity: "all", status: "all", purl: "", ecosystem: "", asset: "" };

export const PAGE_LIMIT = 500;
// The generated client has no findings operation yet, so the path is written once here and sent through its requester.
// eslint-disable-next-line no-restricted-syntax
const BASE = "/api/experimental/findings";

const isSeverity = (v: unknown): v is Severity => SEVERITIES.includes(v as Severity);
const isStatus = (v: unknown): v is Status => STATUSES.includes(v as Status);

/** Reads the filters from URL query values. Unknown values fall back to "all"/empty. */
export function filtersFromQuery(query: Record<string, string | string[] | undefined>): Filters {
  const one = (key: string) => {
    const v = query[key];
    return (Array.isArray(v) ? v[0] : v) ?? "";
  };
  const severity = one("severity");
  const status = one("status");
  return {
    search: one("q"),
    severity: isSeverity(severity) ? severity : "all",
    status: isStatus(status) ? status : "all",
    purl: one("purl"),
    ecosystem: one("ecosystem"),
    asset: one("asset"),
  };
}

/** Writes the filters to URL query values; default values map to `undefined` so they leave the URL. */
export function filtersToQuery(filters: Filters): Record<string, string | undefined> {
  return {
    q: filters.search || undefined,
    severity: filters.severity === "all" ? undefined : filters.severity,
    status: filters.status === "all" ? undefined : filters.status,
    purl: filters.purl || undefined,
    ecosystem: filters.ecosystem || undefined,
    asset: filters.asset || undefined,
  };
}

export function hasActiveFilters(filters: Filters): boolean {
  return JSON.stringify(filters) !== JSON.stringify(EMPTY_FILTERS);
}

/** Server-side filters become query parameters; search, purl and ecosystem filter loaded rows instead. */
export function listQuery(filters: Filters, cursor?: string): string {
  const params = new URLSearchParams();
  if (filters.severity !== "all") params.append("severity", filters.severity);
  if (filters.status !== "all") params.append("status", filters.status);
  if (filters.asset) params.append("asset", filters.asset);
  params.append("limit", String(PAGE_LIMIT));
  if (cursor) params.append("cursor", cursor);
  return params.toString();
}

/** The package ecosystem of a finding: the type of its first package URL (`pkg:npm/x` gives `npm`). */
export function findingEcosystem(finding: Pick<Finding, "evidence">): string | undefined {
  for (const entry of finding.evidence) {
    if (entry.kind !== "package") continue;
    const match = /^pkg:([a-z0-9.+-]+)\//i.exec(entry.ref);
    if (match) return match[1]!.toLowerCase();
  }
  return undefined;
}

/** Narrows loaded rows by search text, purl and ecosystem. */
export function filterRows(rows: readonly Finding[], filters: Filters): Finding[] {
  const query = filters.search.trim().toLowerCase();
  return rows.filter(
    (f) =>
      (!query || `${f.title} ${f.ruleId} ${f.assetId} ${f.source}`.toLowerCase().includes(query)) &&
      (!filters.purl || f.evidence.some((e) => e.kind === "package" && e.ref === filters.purl)) &&
      (!filters.ecosystem || findingEcosystem(f) === filters.ecosystem),
  );
}

export function severityCounts(rows: readonly Finding[]): Record<Severity, number> {
  const counts: Record<Severity, number> = { critical: 0, high: 0, medium: 0, low: 0, info: 0 };
  for (const row of rows) counts[row.severity] += 1;
  return counts;
}

export function ecosystemCounts(rows: readonly Finding[]): { key: string; count: number }[] {
  const counts = new Map<string, number>();
  for (const row of rows) {
    const key = findingEcosystem(row);
    if (key) counts.set(key, (counts.get(key) ?? 0) + 1);
  }
  return [...counts]
    .map(([key, count]) => ({ key, count }))
    .sort((a, b) => b.count - a.count || a.key.localeCompare(b.key));
}

/** Distinct projects (asset ids) in the loaded rows, for the project switcher. */
export function projectsOf(rows: readonly Finding[]): string[] {
  return [...new Set(rows.map((r) => r.assetId))].sort();
}

/** Info findings are inventory, so the list hides them unless the Info filter is on. */
export function listedRows(rows: readonly Finding[], severity: Filters["severity"]): Finding[] {
  return severity === "info" ? [...rows] : rows.filter((r) => r.severity !== "info");
}

export type FindingsFailure = "unavailable" | "error";
export type PageFetcher = (query: string, signal?: AbortSignal) => Promise<FindingsPage>;

/** A 404 means the server does not serve the findings API (the feature is off). */
export function failureReason(error: unknown): FindingsFailure {
  return error instanceof RequestError && error.kind === "not_found" ? "unavailable" : "error";
}

/** Splits a query string into the name to values map the requester takes; repeated names stay repeated. */
export function queryObject(query: string): Record<string, string[]> {
  const out: Record<string, string[]> = {};
  for (const [name, value] of new URLSearchParams(query)) (out[name] ??= []).push(value);
  return out;
}

/** Sends the list request through the client requester, which owns URL building, timeouts and error mapping. */
export function httpFetcher(baseUrl = ""): PageFetcher {
  const request = createRequester({ baseUrl });
  return async (query) => {
    const body = await request<Partial<FindingsPage>>({
      operation: "experimental.findings.list",
      method: "GET",
      path: BASE,
      query: queryObject(query),
      decode: (x) => ({ ok: true, value: x as Partial<FindingsPage> }),
    });
    return { items: body.items ?? [], nextCursor: body.nextCursor, truncated: body.truncated ?? false };
  };
}

/** Holds the loaded rows for one filter set with cursor paging. A newer load supersedes an older one. */
export function createFindingsStore(fetchPage: PageFetcher) {
  const [rows, setRows] = createSignal<Finding[]>([]);
  const [loading, setLoading] = createSignal(false);
  const [failure, setFailure] = createSignal<FindingsFailure | undefined>();
  const [message, setMessage] = createSignal("");
  const [cursor, setCursor] = createSignal<string | undefined>();
  const [truncated, setTruncated] = createSignal(false);
  let attempt = 0;
  let controller: AbortController | undefined;

  const run = async (filters: Filters, next: string | undefined, append: boolean) => {
    controller?.abort();
    const mine = ++attempt;
    controller = new AbortController();
    setLoading(true);
    setFailure(undefined);
    try {
      const page = await fetchPage(listQuery(filters, next), controller.signal);
      if (mine !== attempt) return;
      setRows((current) => (append ? [...current, ...page.items] : page.items));
      setCursor(page.nextCursor);
      setTruncated(page.truncated);
    } catch (error) {
      if (mine !== attempt) return;
      setFailure(failureReason(error));
      setMessage(error instanceof Error ? error.message : "");
    } finally {
      if (mine === attempt) setLoading(false);
    }
  };

  return {
    rows,
    loading,
    failure,
    message,
    hasMore: () => cursor() !== undefined,
    truncated,
    /** Starts a new query, dropping the rows loaded for the previous one. */
    load: (filters: Filters) => {
      setRows([]);
      setCursor(undefined);
      return run(filters, undefined, false);
    },
    more: (filters: Filters) => {
      const next = cursor();
      return next ? run(filters, next, true) : Promise.resolve();
    },
    dispose: () => {
      attempt += 1;
      controller?.abort();
    },
  };
}
export type FindingsStore = ReturnType<typeof createFindingsStore>;
