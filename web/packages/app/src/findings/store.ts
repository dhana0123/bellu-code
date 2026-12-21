import { createRequester, RequestError } from "@bellucode/client";
import { createSignal } from "solid-js";

import { SEVERITIES, STATUSES, type Evidence, type Finding, type FindingsPage, type Severity, type Status } from "./model";
import { findingEcosystem, listQuery, type Filters } from "./filters";
export { SEVERITIES, STATUSES };
export type { Evidence, Finding, FindingsPage, Severity, Status };
export {
  EMPTY_FILTERS,
  filterRows,
  filtersFromQuery,
  filtersToQuery,
  findingEcosystem,
  hasActiveFilters,
  listKey,
  listQuery,
  PAGE_LIMIT,
  SORT_KEYS,
  sortKeyToQuery,
  type Filters,
  type SortKey,
} from "./filters";
// The generated client has no findings operation yet, so the path is written once here and sent through its requester.
// eslint-disable-next-line no-restricted-syntax
const BASE = "/api/experimental/findings";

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

/**
 * Replaces the row with the same id by its updated copy. With a status filter active, a row whose
 * new status no longer matches is removed. Other rows keep their order.
 */
export function applyUpdate(rows: readonly Finding[], updated: Finding, status: Filters["status"]): Finding[] {
  const out: Finding[] = [];
  for (const row of rows) {
    if (row.id !== updated.id) out.push(row);
    else if (status === "all" || updated.status === status) out.push(updated);
  }
  return out;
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

  const run = async (filters: Filters, next: string | undefined, append: boolean, silent = false) => {
    controller?.abort();
    const mine = ++attempt;
    controller = new AbortController();
    if (!silent) {
      setLoading(true);
      setFailure(undefined);
    }
    try {
      const page = await fetchPage(listQuery(filters, next), controller.signal);
      if (mine !== attempt) return;
      setRows((current) => (append ? [...current, ...page.items] : page.items));
      setCursor(page.nextCursor);
      setTruncated(page.truncated);
    } catch (error) {
      if (mine !== attempt || silent) return;
      setFailure(failureReason(error));
      setMessage(error instanceof Error ? error.message : "");
    } finally {
      if (mine === attempt && !silent) setLoading(false);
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
    /**
     * Reloads the first page for the filters without a loading state: the rows stay in place until the page
     * arrives and a failure leaves them as they were. A live status change uses it.
     */
    refresh: (filters: Filters) => run(filters, undefined, false, true),
    more: (filters: Filters) => {
      const next = cursor();
      return next ? run(filters, next, true) : Promise.resolve();
    },
    /** Applies an updated finding to the loaded rows, dropping it when the status filter no longer matches. */
    update: (updated: Finding, filters: Filters) => setRows((current) => applyUpdate(current, updated, filters.status)),
    dispose: () => {
      attempt += 1;
      controller?.abort();
    },
  };
}
export type FindingsStore = ReturnType<typeof createFindingsStore>;
