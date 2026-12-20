import type { Requester, RequestSpec } from "../gen/operations";
import type { ErrorBody, ErrorDetail } from "../gen/types";

export const DEFAULT_TIMEOUT_MS = 30_000;

/** Kinds of failure the screens distinguish in their inline error banner. */
export type RequestErrorKind =
  | "network"
  | "timeout"
  | "unauthorized"
  | "not_found"
  | "validation"
  | "conflict"
  | "unavailable"
  | "server"
  | "decode";

/** Error thrown by every request. `body` is always an ErrorBody (synthesized when the server sent none). */
export class RequestError extends Error {
  readonly kind: RequestErrorKind;
  readonly status: number;
  readonly body: ErrorBody;
  readonly operation: string;

  constructor(kind: RequestErrorKind, operation: string, status: number, body: ErrorBody) {
    super(body.error.message);
    this.name = "RequestError";
    this.kind = kind;
    this.operation = operation;
    this.status = status;
    this.body = body;
  }

  get retryable(): boolean {
    return this.body.error.retryable;
  }
}

export interface RuntimeConfig {
  /** Origin and optional path prefix of the server, e.g. "http://127.0.0.1:4096". Empty means same origin. */
  baseUrl: string;
  /** Replaceable for tests. Defaults to globalThis.fetch. */
  fetch?: typeof fetch;
  /** Defaults to 30 000 ms. */
  timeoutMs?: number;
}

type Query = { [name: string]: unknown } | undefined;

function appendQuery(search: URLSearchParams, query: Query): void {
  if (!query) return;
  for (const name of Object.keys(query).sort()) {
    const value = query[name];
    if (value === undefined || value === null) continue;
    if (Array.isArray(value)) {
      for (const item of value) if (item !== undefined && item !== null) search.append(name, String(item));
    } else {
      search.append(name, String(value));
    }
  }
}

/**
 * buildUrl is the only function in the web workspace that builds server URLs.
 * `{name}` segments of `path` are filled from `params` and percent-encoded.
 */
export function buildUrl(
  baseUrl: string,
  path: string,
  params?: { [name: string]: string },
  query?: Query,
): string {
  const filled = path.replace(/\{([^}]+)\}/g, (_m, name: string) => {
    const value = params?.[name];
    if (value === undefined) throw new Error(`missing path parameter "${name}" for ${path}`);
    return encodeURIComponent(value);
  });
  const search = new URLSearchParams();
  appendQuery(search, query);
  const qs = search.toString();
  return baseUrl.replace(/\/+$/, "") + filled + (qs ? "?" + qs : "");
}

function kindForStatus(status: number): RequestErrorKind {
  if (status === 400 || status === 422) return "validation";
  if (status === 401 || status === 403) return "unauthorized";
  if (status === 404) return "not_found";
  if (status === 409) return "conflict";
  if (status === 503) return "unavailable";
  return "server";
}

function synthesize(code: string, message: string, retryable: boolean): ErrorBody {
  return { error: { code, message, retryable } };
}

function isErrorBody(x: unknown): x is ErrorBody {
  if (typeof x !== "object" || x === null) return false;
  const e = (x as { error?: unknown }).error;
  if (typeof e !== "object" || e === null) return false;
  const d = e as Partial<ErrorDetail>;
  return typeof d.code === "string" && typeof d.message === "string";
}

async function readJson(res: Response): Promise<{ ok: true; value: unknown } | { ok: false }> {
  let text: string;
  try {
    text = await res.text();
  } catch {
    return { ok: false };
  }
  if (text === "") return { ok: true, value: undefined };
  try {
    return { ok: true, value: JSON.parse(text) };
  } catch {
    return { ok: false };
  }
}

/** Maps a non-2xx response to a RequestError. Never throws. */
async function mapErrorResponse(operation: string, res: Response): Promise<RequestError> {
  const parsed = await readJson(res);
  const kind = kindForStatus(res.status);
  if (parsed.ok && isErrorBody(parsed.value)) {
    const body = parsed.value;
    return new RequestError(kind, operation, res.status, {
      error: { ...body.error, retryable: body.error.retryable === true },
    });
  }
  // Some routes answer with a flat `{ message, code }` body instead of the ErrorBody envelope.
  const flat =
    parsed.ok && typeof parsed.value === "object" && parsed.value !== null
      ? (parsed.value as { message?: unknown; code?: unknown; field?: unknown })
      : undefined;
  if (flat && typeof flat.message === "string" && flat.message !== "") {
    const body = synthesize(typeof flat.code === "string" ? flat.code : kind, flat.message, res.status === 503);
    // A 400 can name the offending request field; keep it so forms can show the message next to it.
    if (typeof flat.field === "string" && flat.field !== "") body.error.fields = [{ path: flat.field, reason: flat.message }];
    return new RequestError(kind, operation, res.status, body);
  }
  const text = res.statusText || `HTTP ${res.status}`;
  return new RequestError(kind, operation, res.status, synthesize(kind, text, res.status === 503));
}

/**
 * createRequester returns the Requester the generated operations expect.
 * It sends cookies (the auth cookie), times out after 30 s by default and
 * rejects with a RequestError for every failure.
 */
export function createRequester(config: RuntimeConfig): Requester {
  const timeoutMs = config.timeoutMs ?? DEFAULT_TIMEOUT_MS;
  return async function request<R>(spec: RequestSpec<R>): Promise<R> {
    const doFetch = config.fetch ?? globalThis.fetch.bind(globalThis);
    const url = buildUrl(config.baseUrl, spec.path, spec.params, spec.query);
    const headers: Record<string, string> = { Accept: "application/json" };
    let body: string | undefined;
    if (spec.body !== undefined) {
      headers["Content-Type"] = "application/json";
      body = JSON.stringify(spec.body);
    }

    const controller = new AbortController();
    let timedOut = false;
    const timer = setTimeout(() => {
      timedOut = true;
      controller.abort();
    }, timeoutMs);

    try {
      let res: Response;
      try {
        res = await doFetch(url, {
          method: spec.method,
          headers,
          body,
          credentials: "include",
          signal: controller.signal,
        });
      } catch (cause) {
        if (timedOut) {
          throw new RequestError(
            "timeout",
            spec.operation,
            0,
            synthesize("timeout", `${spec.operation} timed out after ${timeoutMs} ms`, true),
          );
        }
        const message = cause instanceof Error && cause.message ? cause.message : "network error";
        throw new RequestError("network", spec.operation, 0, synthesize("network", message, true));
      }

      if (!res.ok) throw await mapErrorResponse(spec.operation, res);

      if (!spec.decode) return undefined as R;
      const parsed = await readJson(res);
      if (!parsed.ok) {
        if (timedOut) {
          throw new RequestError("timeout", spec.operation, res.status, synthesize("timeout", `${spec.operation} timed out`, true));
        }
        throw new RequestError("decode", spec.operation, res.status, synthesize("decode", "response is not valid JSON", false));
      }
      const decoded = spec.decode(parsed.value);
      if (!decoded.ok) {
        const first = decoded.errors[0];
        const message = first ? `${first.path}: ${first.message}` : "response failed to decode";
        throw new RequestError("decode", spec.operation, res.status, synthesize("decode", message, false));
      }
      return decoded.value;
    } finally {
      clearTimeout(timer);
    }
  };
}
