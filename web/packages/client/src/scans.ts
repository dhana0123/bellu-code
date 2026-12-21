import { createOperations, type Requester } from "./gen/operations";
import type { DevicePoll, DeviceStart, IntelConnectStart, IntelDisconnect, IntelloginStatus } from "./gen/types";
import { buildUrl, RequestError } from "./runtime/request";

// Hand-written bindings for the scan routes copied from bellud. They are not in the generated contract yet.

export interface ScanEngineResult {
  name: string;
  status: string;
  reason?: string;
}

/** Lifecycle status of a scan root's latest project scan. */
export type ScanStatus = "never" | "queued" | "running" | "succeeded" | "failed" | (string & {});

/** A scan root (project) as the server lists it. */
export interface ScanRoot {
  path: string;
  assetId?: string;
  source?: string;
  status: ScanStatus;
  /** Whole percent of the running scan, when the server reports one. */
  percent?: number;
  /** Always sent by the server; optional here so existing fixtures compile. */
  autoScan?: boolean;
  lastTriggeredAt?: string;
  scanId?: string;
  startedAt?: string;
  endedAt?: string;
  error?: string;
  toolVersion?: string;
  rulePackVersion?: string;
  dataSource?: string;
  partial?: boolean;
  engines: ScanEngineResult[];
  /** Finding counts by severity. */
  severity?: Record<string, number>;
  warnings?: string[];
}

/** One `event` message of the per-scan stream. */
export interface ScanStreamEvent {
  seq: number;
  ts: string;
  /** "engine_start" | "engine_end" | "file" | "warning" */
  kind: string;
  engine?: string;
  file?: string;
  status?: string;
  reason?: string;
  message?: string;
}

/** A parsed message of the per-scan stream. Only `event` messages carry an id. */
export type ScanStreamMessage =
  | { kind: "progress"; percent: number }
  | { kind: "event"; id: string; event: ScanStreamEvent }
  | { kind: "done"; status: string };

export interface OpenStreamOptions {
  /** Id of the last `event` message applied; sent as `Last-Event-ID`. */
  lastEventId?: string;
  signal: AbortSignal;
}

/** A scanner entry as the server lists it. */
export interface ScannerEntry {
  name: string;
  kind: string;
  version: string;
  license: string;
}

export interface ScannerPage {
  items: ScannerEntry[];
  unavailableKinds?: string[];
  /** Whether bellu-scan resolved; absent on servers that do not report it. */
  belluScan?: { available: boolean; searched: string[]; setting: string };
}

export interface ScanRootPage {
  items: ScanRoot[];
  available?: boolean;
}

/** Body of the project scan start; `engines` omitted runs every enabled engine. */
export interface StartProjectBody {
  directory: string;
  force?: boolean;
  engines?: string[];
}
/** A started scan carries `scanId`; a scan skipped as unchanged carries `skipped`. */
export interface StartProjectResult {
  scanId?: string;
  directory?: string;
  skipped?: boolean;
}
export type CveMode = "db" | "graph" | (string & {});
/** The CVE data state the server reports. */
export interface CveStatus {
  mode: CveMode;
  dbInstalled: boolean;
  dataAgeHours: number;
  stale: boolean;
  staleLimitHours: number;
  graphEnabled?: boolean;
}
/**
 * Bellu Intel sign-in routes. Each call rejects with a RequestError on a non-2xx
 * response, a network failure or a response that does not match the contract.
 */
export interface IntelApi {
  status(): Promise<IntelloginStatus>;
  connect: { start(): Promise<IntelConnectStart> };
  device: { start(): Promise<DeviceStart>; poll(): Promise<DevicePoll> };
  disconnect(): Promise<IntelDisconnect>;
}
export interface ScansApi {
  scanners(): Promise<ScannerPage>;
  roots(): Promise<ScanRootPage>;
  startProject?(body: StartProjectBody): Promise<StartProjectResult>;
  cveStatus?(): Promise<CveStatus>;
  /** Absent on servers and fixtures without Bellu Intel sign-in. */
  intel?: IntelApi;
  /** Sets the auto-scan flag of a project root and returns the updated root. */
  setAutoScan?(path: string, autoScan: boolean): Promise<ScanRoot>;
  /**
   * Reads the SSE stream of one scan. Iteration ends when the server closes
   * the response (after `done`, or so the caller can reconnect). Rejects with a
   * RequestError when the response is not 2xx or the connection fails.
   */
  openStream?(scanId: string, opts: OpenStreamOptions): AsyncIterable<ScanStreamMessage>;
}

/** Where `openStream` sends its fetch. The requester does not expose these. */
export interface ScansStreamConfig {
  baseUrl?: string;
  fetch?: typeof fetch;
}

interface SseFrame {
  id?: string;
  event: string;
  data: string;
}

/** Splits an SSE byte stream into frames. Comment lines (`:keepalive`) are dropped. */
export async function* readSseFrames(body: ReadableStream<Uint8Array>): AsyncGenerator<SseFrame> {
  const reader = body.getReader();
  const decoder = new TextDecoder();
  let buf = "";
  let id: string | undefined;
  let event = "";
  let data: string[] = [];
  const flush = (): SseFrame | undefined => {
    const frame = data.length > 0 ? { id, event: event || "message", data: data.join("\n") } : undefined;
    // `id` persists across frames per the SSE spec, but the server sends it only with events.
    event = "";
    data = [];
    id = undefined;
    return frame;
  };
  const line = (l: string): SseFrame | undefined => {
    if (l === "") return flush();
    if (l.startsWith(":")) return undefined;
    const i = l.indexOf(":");
    const field = i < 0 ? l : l.slice(0, i);
    let value = i < 0 ? "" : l.slice(i + 1);
    if (value.startsWith(" ")) value = value.slice(1);
    if (field === "id") id = value;
    else if (field === "event") event = value;
    else if (field === "data") data.push(value);
    return undefined;
  };
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      buf += decoder.decode(value, { stream: true });
      let m: RegExpExecArray | null;
      while ((m = /\r\n|\n|\r/.exec(buf))) {
        const l = buf.slice(0, m.index);
        buf = buf.slice(m.index + m[0].length);
        const f = line(l);
        if (f) yield f;
      }
    }
    buf += decoder.decode();
    if (buf !== "") {
      const f = line(buf);
      if (f) yield f;
    }
    // An unterminated final frame is incomplete and is dropped.
  } finally {
    reader.cancel().catch(() => {});
  }
}

function isObject(x: unknown): x is Record<string, unknown> {
  return typeof x === "object" && x !== null && !Array.isArray(x);
}

/** Turns one frame into a message, or undefined for an unknown or malformed frame. */
export function parseScanFrame(frame: SseFrame): ScanStreamMessage | undefined {
  let v: unknown;
  try {
    v = JSON.parse(frame.data);
  } catch {
    return undefined;
  }
  if (!isObject(v)) return undefined;
  if (frame.event === "progress") {
    return typeof v.percent === "number" ? { kind: "progress", percent: v.percent } : undefined;
  }
  if (frame.event === "done") {
    return typeof v.status === "string" ? { kind: "done", status: v.status } : undefined;
  }
  if (frame.event === "event") {
    if (typeof v.seq !== "number" || typeof v.kind !== "string") return undefined;
    return {
      kind: "event",
      id: frame.id ?? String(v.seq),
      event: v as unknown as ScanStreamEvent,
    };
  }
  return undefined;
}

/** Parses an SSE response body into scan stream messages, skipping malformed frames. */
export async function* parseScanStream(body: ReadableStream<Uint8Array>): AsyncGenerator<ScanStreamMessage> {
  for await (const frame of readSseFrames(body)) {
    const msg = parseScanFrame(frame);
    if (msg) yield msg;
  }
}

function statusKind(status: number): RequestError["kind"] {
  if (status === 400 || status === 422) return "validation";
  if (status === 401 || status === 403) return "unauthorized";
  if (status === 404) return "not_found";
  if (status === 409) return "conflict";
  if (status === 503) return "unavailable";
  return "server";
}

async function* openScanStream(
  config: ScansStreamConfig,
  scanId: string,
  opts: OpenStreamOptions,
): AsyncGenerator<ScanStreamMessage> {
  const operation = "experimental.scans.events";
  const doFetch = config.fetch ?? globalThis.fetch.bind(globalThis);
  const url = buildUrl(config.baseUrl ?? "", "/api/experimental/scans/{id}/events", { id: scanId });
  const headers: Record<string, string> = { Accept: "text/event-stream" };
  if (opts.lastEventId !== undefined && opts.lastEventId !== "") headers["Last-Event-ID"] = opts.lastEventId;
  let res: Response;
  try {
    res = await doFetch(url, { method: "GET", headers, credentials: "include", signal: opts.signal });
  } catch (cause) {
    if (opts.signal.aborted) throw cause;
    const message = cause instanceof Error && cause.message ? cause.message : "network error";
    throw new RequestError("network", operation, 0, { error: { code: "network", message, retryable: true } });
  }
  if (!res.ok) {
    const kind = statusKind(res.status);
    throw new RequestError(kind, operation, res.status, {
      error: { code: kind, message: res.statusText || `HTTP ${res.status}`, retryable: res.status >= 500 },
    });
  }
  if (!res.body) return;
  yield* parseScanStream(res.body);
}

/** Binds the scanner and project list routes to a requester. */
export function createScansApi(request: Requester, stream: ScansStreamConfig = {}): ScansApi {
  const accept = <T>(x: unknown) => ({ ok: true as const, value: x as T });
  const intel = createOperations(request).intel;
  return {
    intel: {
      status: () => intel.status(),
      connect: { start: () => intel.connect.start() },
      device: { start: () => intel.device.start(), poll: () => intel.device.poll() },
      disconnect: () => intel.disconnect(),
    },
    scanners: () =>
      request<ScannerPage>({
        operation: "experimental.scans.scanners",
        method: "GET",
        path: "/api/experimental/scans/scanners",
        decode: accept<ScannerPage>,
      }),
    roots: () =>
      request<ScanRootPage>({
        operation: "experimental.scans.roots",
        method: "GET",
        path: "/api/experimental/scans/projects",
        decode: accept<ScanRootPage>,
      }),
    startProject: (body) =>
      request<StartProjectResult>({
        operation: "experimental.scans.project",
        method: "POST",
        path: "/api/experimental/scans/projects",
        body,
        decode: accept<StartProjectResult>,
      }),
    setAutoScan: (path, autoScan) =>
      request<ScanRoot>({
        operation: "experimental.scans.autoScan",
        method: "PUT",
        path: "/api/experimental/scans/projects/{id}/auto-scan",
        params: { id: path },
        body: { autoScan },
        decode: accept<ScanRoot>,
      }),
    openStream: (scanId, opts) => openScanStream(stream, scanId, opts),
    cveStatus: () =>
      request<CveStatus>({
        operation: "experimental.cve.status",
        method: "GET",
        path: "/api/experimental/cve/status",
        decode: accept<CveStatus>,
      }),
  };
}
