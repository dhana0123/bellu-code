import type { Requester } from "./gen/operations";

// Hand-written bindings for the findings routes served by bellud. They are not in the generated contract yet.

export interface FindingEvidence {
  kind: string;
  ref: string;
  line?: number;
  excerpt?: string;
}

/** The model's labelled assessment of a code finding. Present on the detail only. */
export interface AiAssessment {
  label: string;
  verdict: string;
  reason: string;
  evidence: unknown[];
  model: string;
  reviewedAt: string;
}

/** One status change in a finding's audit trail. */
export interface FindingEvent {
  seq: number;
  at: string;
  actor: string;
  prevStatus?: string;
  newStatus: string;
  reason?: string;
}

/** A finding as the list route returns it. */
export interface Finding {
  id: string;
  ruleId: string;
  title: string;
  description: string;
  category: string;
  type: string;
  severity: string;
  status: string;
  assetId: string;
  evidence: FindingEvidence[];
  firstSeen: string;
  lastSeen: string;
  resolvedAt?: string;
  source: string;
  sourceRevision?: string;
  rulePackVersion?: string;
  occurrences: number;
  riskScore?: number;
  unmappedSeverity?: boolean;
  details?: unknown;
  /** Code findings only. */
  file?: string;
  startLine?: number;
  endLine?: number;
  verificationState?: string;
  evidenceMethod?: string;
  aiAssessment?: AiAssessment;
  events?: FindingEvent[];
}

/** A finding with its status history, as the get and status routes return it. */
export interface FindingDetail extends Finding {
  events: FindingEvent[];
}

export interface FindingsPage {
  items: Finding[];
  nextCursor?: string;
  truncated?: boolean;
}

/** List query. Array values repeat the parameter. Undefined values are left out. */
export type FindingsListQuery = Record<string, string | number | boolean | readonly string[] | undefined>;

/** Body of the status change. `until` is an RFC 3339 timestamp. */
export interface SetStatusBody {
  status: string;
  reason?: string;
  until?: string;
}

/** The code around a finding. Lines are 1-based; `firstLine` is the number of `lines[0]`. */
export interface SourceWindow {
  path: string;
  firstLine: number;
  startLine: number;
  endLine: number;
  lines: string[];
  truncated: boolean;
}

export interface SourceOptions {
  context?: number;
  full?: boolean;
}

export interface FindingsApi {
  list(query?: FindingsListQuery): Promise<FindingsPage>;
  get(id: string): Promise<FindingDetail>;
  setStatus(id: string, body: SetStatusBody): Promise<FindingDetail>;
  /**
   * The code of a finding's file. A number (or `{ context }`) is the lines around the finding, 5 by default;
   * `{ full: true }` is the whole file up to 1 MiB, with the finding's lines still in startLine/endLine.
   */
  source(id: string, options?: number | SourceOptions): Promise<SourceWindow>;
}

/** Binds the findings routes to a requester. */
export function createFindingsApi(request: Requester): FindingsApi {
  const accept = <T>(x: unknown) => ({ ok: true as const, value: x as T });
  // The generated client has no findings operations yet, so the path is written once here.
  // eslint-disable-next-line no-restricted-syntax
  const base = "/api/experimental/findings";
  return {
    list: (query) =>
      request<FindingsPage>({
        operation: "experimental.findings.list",
        method: "GET",
        path: base,
        query: query ? { ...query } : undefined,
        decode: accept<FindingsPage>,
      }),
    get: (id) =>
      request<FindingDetail>({
        operation: "experimental.findings.get",
        method: "GET",
        path: `${base}/{id}`,
        params: { id },
        decode: accept<FindingDetail>,
      }),
    setStatus: (id, body) =>
      request<FindingDetail>({
        operation: "experimental.findings.setStatus",
        method: "POST",
        path: `${base}/{id}/status`,
        params: { id },
        body,
        decode: accept<FindingDetail>,
      }),
    source: (id, options) => {
      const opts = typeof options === "number" ? { context: options } : (options ?? {});
      const query: Record<string, string | number> = {};
      if (opts.context !== undefined) query.context = opts.context;
      if (opts.full) query.full = "1";
      return request<SourceWindow>({
        operation: "experimental.findings.source",
        method: "GET",
        path: `${base}/{id}/source`,
        params: { id },
        query: Object.keys(query).length > 0 ? query : undefined,
        decode: accept<SourceWindow>,
      });
    },
  };
}
