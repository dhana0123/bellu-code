import { RequestError, type StartProjectResult } from "@bellucode/client";

/** What a project scan trigger came to. Exactly one variant per request. */
export type TriggerOutcome =
  | { type: "started"; scanId: string }
  | { type: "skipped" }
  | { type: "unavailable" }
  | { type: "queue_full" }
  | { type: "invalid"; message: string }
  | { type: "failed" };

/** Classifies the value `startProject` resolved with, or the error it threw. */
export function classifyTrigger(input: StartProjectResult | unknown): TriggerOutcome {
  if (input instanceof RequestError) return fromError(input);
  if (input instanceof Error || typeof input !== "object" || input === null) return { type: "failed" };
  const result = input as StartProjectResult;
  if (typeof result.scanId === "string" && result.scanId !== "") return { type: "started", scanId: result.scanId };
  if (result.skipped === true) return { type: "skipped" };
  return { type: "failed" };
}

function fromError(err: RequestError): TriggerOutcome {
  if (err.status === 404) return { type: "unavailable" };
  if (err.status === 409) {
    const code = err.body?.error?.code;
    if (code === "scanner_unavailable") return { type: "unavailable" };
    if (code === "queue_full") return { type: "queue_full" };
    return { type: "failed" };
  }
  if (err.status === 400) return { type: "invalid", message: err.body?.error?.message || err.message };
  return { type: "failed" };
}
