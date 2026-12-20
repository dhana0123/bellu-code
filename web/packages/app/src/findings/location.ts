import { createFindingsApi, createRequester, type FindingsApi } from "@bellucode/client";
import type { Evidence, Finding } from "./store";

/** The code location of a finding: its first file evidence, or the first evidence that has a line. */
export function findingLocation(finding: Pick<Finding, "evidence">): Evidence | undefined {
  return (
    finding.evidence.find((item) => item.kind === "file" && item.ref) ??
    finding.evidence.find((item) => item.line !== undefined && item.ref)
  );
}

/** `path:line`, or just the path when the evidence has no line. */
export const fileHref = (path: string, line: number | undefined) => (line === undefined ? path : `${path}:${line}`);

export const defaultFindingsApi = (): FindingsApi => createFindingsApi(createRequester({ baseUrl: "" }));
