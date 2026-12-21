import { createOperations } from "./gen/operations";
import { createRequester, type RuntimeConfig } from "./runtime/request";
import { subscribe, type SubscribeOptions } from "./runtime/subscribe";

export * from "./gen/types";
export { decodeEvent, EVENT_TYPES } from "./gen/events";
export type { BelluEvent, BelluEventOf, BelluEventType } from "./gen/events";
export type { DecodeError, Result } from "./gen/decode";
export { createOperations } from "./gen/operations";
export type { Requester, RequestSpec, StreamSpec } from "./gen/operations";
export { buildUrl, createRequester, DEFAULT_TIMEOUT_MS, RequestError } from "./runtime/request";
export type { RequestErrorKind, RuntimeConfig } from "./runtime/request";
export { subscribe } from "./runtime/subscribe";
export type {
  EventSourceFactory,
  EventSourceLike,
  StreamDecodeError,
  SubscribeOptions,
} from "./runtime/subscribe";

/** createClient wires the generated operations to the runtime for one server. */
export function createClient(config: RuntimeConfig) {
  const ops = createOperations(createRequester(config));
  return {
    ...ops,
    /** Opens the Event_Stream on this server. Returns a function that closes it. */
    subscribe: (
      handlers: Omit<SubscribeOptions<import("./gen/types").Event>, "baseUrl" | "spec">,
      query?: { last_event_id?: string },
    ) => subscribe({ ...handlers, baseUrl: config.baseUrl, spec: ops.event.subscribe(query) }),
  };
}
export { createScansApi, parseScanStream } from "./scans";
export type {
  CveMode,
  CveStatus,
  IntelApi,
  OpenStreamOptions,
  ScanEngineResult,
  ScannerEntry,
  ScannerPage,
  ScanRoot,
  ScanRootPage,
  ScansApi,
  ScansStreamConfig,
  ScanStatus,
  ScanStreamEvent,
  ScanStreamMessage,
  StartProjectBody,
  StartProjectResult,
} from "./scans";
export { createFindingsApi } from "./findings";
export type {
  AiAssessment,
  Finding,
  FindingDetail,
  FindingEvent,
  FindingEvidence,
  FindingsApi,
  FindingsListQuery,
  FindingsPage,
  SetStatusBody,
  SourceOptions,
  SourceWindow,
} from "./findings";

export { openTerminal, terminalResize, terminalUrl } from "./terminal";
