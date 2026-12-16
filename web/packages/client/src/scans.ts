import type { Requester } from "./gen/operations";

// Hand-written bindings for the scan routes copied from bellud. They are not in the generated contract yet.

export interface ScanEngineResult {
  name: string;
  status: string;
  reason?: string;
}

/** A scan root (project) as the server lists it. */
export interface ScanRoot {
  path: string;
  assetId?: string;
  status: string;
  /** Whole percent of the running scan, when the server reports one. */
  percent?: number;
  scanId?: string;
  error?: string;
  engines: ScanEngineResult[];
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
export interface ScansApi {
  scanners(): Promise<ScannerPage>;
  roots(): Promise<ScanRootPage>;
  startProject?(body: StartProjectBody): Promise<StartProjectResult>;
  cveStatus?(): Promise<CveStatus>;
}

/** Binds the scanner and project list routes to a requester. */
export function createScansApi(request: Requester): ScansApi {
  const accept = <T>(x: unknown) => ({ ok: true as const, value: x as T });
  return {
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
    cveStatus: () =>
      request<CveStatus>({
        operation: "experimental.cve.status",
        method: "GET",
        path: "/api/experimental/cve/status",
        decode: accept<CveStatus>,
      }),
  };
}
