import { SEVERITIES, STATUSES, type Finding, type Severity, type Status } from "./model";

export const SORT_KEYS = [
  "severity",
  "-severity",
  "risk_score",
  "-risk_score",
  "first_seen",
  "-first_seen",
  "last_seen",
  "-last_seen",
] as const;
export type SortKey = (typeof SORT_KEYS)[number];

export interface Filters {
  search: string;
  severity: Severity | "all";
  status: Status | "all";
  /** "" means any. The server validates these values. */
  type: string;
  category: string;
  source: string;
  /** The project (asset) the list is limited to. */
  asset: string;
  /** A package URL; matches rows with a `package` evidence entry for it. */
  purl: string;
  ecosystem: string;
  /** Matches rows with a `file` evidence entry whose ref contains this text. */
  file: string;
  /** "" means the default, `-last_seen`. */
  sort: SortKey | "";
}

export const EMPTY_FILTERS: Filters = {
  search: "",
  severity: "all",
  status: "all",
  type: "",
  category: "",
  source: "",
  asset: "",
  purl: "",
  ecosystem: "",
  file: "",
  sort: "",
};

export const PAGE_LIMIT = 500;
export const DEFAULT_SORT: SortKey = "-last_seen";

const isSeverity = (v: unknown): v is Severity => SEVERITIES.includes(v as Severity);
const isStatus = (v: unknown): v is Status => STATUSES.includes(v as Status);
const isSortKey = (v: unknown): v is SortKey => SORT_KEYS.includes(v as SortKey);

/** The server `sort` value for a sort choice: `-` prefix for descending, `-last_seen` when unset. */
export function sortKeyToQuery(sort: SortKey | ""): SortKey {
  return sort === "" ? DEFAULT_SORT : sort;
}

/** Reads the filters from URL query values. A value outside the allowed set is treated as unset. */
export function filtersFromQuery(query: Record<string, string | string[] | undefined>): Filters {
  const one = (key: string) => {
    const v = query[key];
    return (Array.isArray(v) ? v[0] : v) ?? "";
  };
  const severity = one("severity");
  const status = one("status");
  const sort = one("sort");
  return {
    search: one("q"),
    severity: isSeverity(severity) ? severity : "all",
    status: isStatus(status) ? status : "all",
    type: one("type"),
    category: one("category"),
    source: one("source"),
    asset: one("asset"),
    purl: one("purl"),
    ecosystem: one("ecosystem"),
    file: one("file"),
    sort: isSortKey(sort) ? sort : "",
  };
}

/** Writes the filters to URL query values; default values map to `undefined` so they leave the URL. */
export function filtersToQuery(filters: Filters): Record<string, string | undefined> {
  return {
    q: filters.search || undefined,
    severity: filters.severity === "all" ? undefined : filters.severity,
    status: filters.status === "all" ? undefined : filters.status,
    type: filters.type || undefined,
    category: filters.category || undefined,
    source: filters.source || undefined,
    asset: filters.asset || undefined,
    purl: filters.purl || undefined,
    ecosystem: filters.ecosystem || undefined,
    file: filters.file || undefined,
    sort: filters.sort || undefined,
  };
}

export function hasActiveFilters(filters: Filters): boolean {
  return JSON.stringify(filters) !== JSON.stringify(EMPTY_FILTERS);
}

/** Server-side filters become query parameters; search, purl, ecosystem and file filter loaded rows instead. */
export function listQuery(filters: Filters, cursor?: string): string {
  const params = new URLSearchParams();
  if (filters.severity !== "all") params.append("severity", filters.severity);
  if (filters.status !== "all") params.append("status", filters.status);
  if (filters.type) params.append("type", filters.type);
  if (filters.category) params.append("category", filters.category);
  if (filters.source) params.append("source", filters.source);
  if (filters.asset) params.append("asset", filters.asset);
  params.append("sort", sortKeyToQuery(filters.sort));
  params.append("limit", String(PAGE_LIMIT));
  if (cursor) params.append("cursor", cursor);
  return params.toString();
}

/** Identifies the server-side part of the filters; a change means a new load. */
export function listKey(filters: Filters): string {
  return listQuery(filters);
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

/** Narrows loaded rows by search text, purl, ecosystem and file. */
export function filterRows(rows: readonly Finding[], filters: Filters): Finding[] {
  const query = filters.search.trim().toLowerCase();
  const file = filters.file.toLowerCase();
  return rows.filter(
    (f) =>
      (!query || `${f.title} ${f.ruleId} ${f.assetId} ${f.source}`.toLowerCase().includes(query)) &&
      (!filters.purl || f.evidence.some((e) => e.kind === "package" && e.ref === filters.purl)) &&
      (!filters.ecosystem || findingEcosystem(f) === filters.ecosystem) &&
      (!file || f.evidence.some((e) => e.kind === "file" && e.ref.toLowerCase().includes(file))),
  );
}
