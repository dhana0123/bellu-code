export * as Scans from "./scans.js"
import { Schema } from "effect"
import { optional } from "./schema.js"
// Mirrors services/bellud/internal/api/scans. Timestamps are RFC 3339 strings produced by the Go server.
export const Kind = Schema.Literals([
  "sbom",
  "vulnerability",
  "misconfiguration",
  "secret",
  "posture",
  "data_classification",
  "ai_inventory",
  "code",
]).annotate({ identifier: "Scans.Kind" })
export type Kind = typeof Kind.Type
export const TargetType = Schema.Literals(["repository", "image", "host", "cloud_account", "cluster"]).annotate({
  identifier: "Scans.TargetType",
})
export type TargetType = typeof TargetType.Type
export const Status = Schema.Literals([
  "queued",
  "running",
  "succeeded",
  "failed",
  "cancelled",
  "skipped_unchanged",
]).annotate({ identifier: "Scans.Status" })
export type Status = typeof Status.Type
export const TargetID = Schema.String.annotate({ identifier: "Scans.TargetID" }).check(
  Schema.isNonEmpty(),
  Schema.isMaxLength(512),
)
export type TargetID = typeof TargetID.Type
export const Job = Schema.Struct({
  id: Schema.String,
  kind: Kind,
  targetType: TargetType,
  targetId: Schema.String,
  status: Status,
  reason: optional(Schema.String),
  queuedAt: Schema.String,
  startedAt: optional(Schema.String),
  endedAt: optional(Schema.String),
  created: Schema.Int,
  updated: Schema.Int,
  resolved: Schema.Int,
  durationMs: optional(Schema.Int),
  scannerVersions: Schema.Record(Schema.String, Schema.String),
  costUsd: optional(Schema.Number),
  reviewedCount: optional(Schema.Int),
  unverifiedCount: optional(Schema.Int),
  foxguardVersion: optional(Schema.String),
}).annotate({ identifier: "Scans.Job" })
export interface Job extends Schema.Schema.Type<typeof Job> {}
export const JobPage = Schema.Struct({
  items: Schema.Array(Job),
  nextCursor: optional(Schema.String),
  truncated: Schema.Boolean,
}).annotate({ identifier: "Scans.JobPage" })
export interface JobPage extends Schema.Schema.Type<typeof JobPage> {}
export const Scanner = Schema.Struct({
  name: Schema.String,
  kind: Kind,
  version: Schema.String,
  license: Schema.String,
  libraries: optional(Schema.Record(Schema.String, Schema.String)),
  lastRun: optional(Job),
}).annotate({ identifier: "Scans.Scanner" })
export interface Scanner extends Schema.Schema.Type<typeof Scanner> {}
export const CodeScannerStatus = Schema.Struct({
  scannerBinaryFound: Schema.Boolean,
  scannerVersion: Schema.String,
  foxguardBinaryFound: optional(Schema.Boolean).annotate({
    description: "Deprecated: same value as scannerBinaryFound. Sent for one release, then removed.",
  }),
  foxguardVersion: optional(Schema.String).annotate({
    description: "Deprecated: same value as scannerVersion. Sent for one release, then removed.",
  }),
  verifierEnabled: Schema.Boolean,
  verifierProviderConfigured: Schema.Boolean,
}).annotate({ identifier: "Scans.CodeScannerStatus" })
export interface CodeScannerStatus extends Schema.Schema.Type<typeof CodeScannerStatus> {}
export const ScannerPage = Schema.Struct({
  items: Schema.Array(Scanner),
  nextCursor: optional(Schema.String),
  truncated: Schema.Boolean,
  unavailableKinds: optional(Schema.Array(Kind)),
  codeScanner: optional(CodeScannerStatus),
}).annotate({ identifier: "Scans.ScannerPage" })
export interface ScannerPage extends Schema.Schema.Type<typeof ScannerPage> {}
export const EnqueueInput = Schema.Struct({
  kind: Kind,
  targetType: TargetType,
  targetId: TargetID,
}).annotate({ identifier: "Scans.EnqueueInput" })
export interface EnqueueInput extends Schema.Schema.Type<typeof EnqueueInput> {}
export const ScheduleInput = Schema.Struct({
  kind: Kind,
  targetType: TargetType,
  intervalSeconds: Schema.Int.check(Schema.isBetween({ minimum: 900, maximum: 2592000 })),
  enabled: Schema.Boolean,
}).annotate({ identifier: "Scans.ScheduleInput" })
export interface ScheduleInput extends Schema.Schema.Type<typeof ScheduleInput> {}
export const Schedule = Schema.Struct({
  kind: Kind,
  targetType: TargetType,
  targetId: Schema.String,
  intervalSeconds: Schema.Int,
  enabled: Schema.Boolean,
}).annotate({ identifier: "Scans.Schedule" })
export interface Schedule extends Schema.Schema.Type<typeof Schedule> {}
export const ScanMode = Schema.Literals(["full", "incremental", "diff", "staged"]).annotate({
  identifier: "Scans.ScanMode",
})
export const ProjectScanInput = Schema.Struct({
  directory: Schema.String.annotate({ description: "Absolute path of the project directory." }),
  force: optional(Schema.Boolean).annotate({ description: "Scan even when the content is unchanged. Default false." }),
  mode: optional(ScanMode).annotate({
    description:
      "full (default), incremental (reuses the file cache, same findings as full), diff (files changed since ref) or staged (git staged files). Diff, staged and baseline scans cover part of the project: they never resolve findings they do not list and are never skipped as unchanged.",
  }),
  ref: optional(Schema.String).annotate({ description: "Git ref to compare with. Required when mode is diff." }),
  baseline: optional(Schema.String).annotate({
    description: "Absolute path of a baseline file. Findings listed in it are left out of the scan.",
  }),
}).annotate({ identifier: "Scans.ProjectScanInput" })
export interface ProjectScanInput extends Schema.Schema.Type<typeof ProjectScanInput> {}
export const ProjectScanAccepted = Schema.Struct({
  scanId: Schema.String,
  directory: Schema.String,
}).annotate({ identifier: "Scans.ProjectScanAccepted" })
export interface ProjectScanAccepted extends Schema.Schema.Type<typeof ProjectScanAccepted> {}
export const ProjectScanSkipped = Schema.Struct({
  skipped: Schema.Literal(true),
}).annotate({ identifier: "Scans.ProjectScanSkipped" })
export interface ProjectScanSkipped extends Schema.Schema.Type<typeof ProjectScanSkipped> {}
export const RootStatus = Schema.Literals(["never", "queued", "running", "succeeded", "failed"]).annotate({
  identifier: "Scans.RootStatus",
})
export type RootStatus = typeof RootStatus.Type
export const EngineStatus = Schema.Struct({
  name: Schema.String,
  status: Schema.Literals(["ran", "skipped", "failed"]),
  reason: optional(Schema.String),
  dataSource: optional(Schema.String),
  unresolvedPurls: optional(Schema.Int),
}).annotate({ identifier: "Scans.EngineStatus" })
export interface EngineStatus extends Schema.Schema.Type<typeof EngineStatus> {}
export const ProjectRoot = Schema.Struct({
  path: Schema.String,
  source: Schema.Literals(["api", "env", "user"]).annotate({
    description: "env roots come from configuration and cannot be removed.",
  }),
  addedAt: Schema.String,
  status: RootStatus,
  scanId: optional(Schema.String),
  startedAt: optional(Schema.String),
  endedAt: optional(Schema.String),
  error: optional(Schema.String),
  toolVersion: optional(Schema.String),
  rulePackVersion: optional(Schema.String),
  dataSource: optional(Schema.String),
  unresolvedPurls: optional(Schema.Int),
  mode: optional(ScanMode).annotate({ description: "Mode of the latest scan." }),
  partial: optional(Schema.Boolean).annotate({
    description: "True when the counts cover only part of the project (diff, staged or baseline scan).",
  }),
  engines: Schema.Array(EngineStatus),
  severity: Schema.Record(Schema.String, Schema.Int),
  warnings: Schema.Array(Schema.String),
}).annotate({ identifier: "Scans.ProjectRoot" })
export interface ProjectRoot extends Schema.Schema.Type<typeof ProjectRoot> {}
export const ProjectRootPage = Schema.Struct({
  items: Schema.Array(ProjectRoot),
  available: Schema.Boolean.annotate({ description: "False when bellu-scan is not enabled or cannot run." }),
}).annotate({ identifier: "Scans.ProjectRootPage" })
export interface ProjectRootPage extends Schema.Schema.Type<typeof ProjectRootPage> {}
export const RootInput = Schema.Struct({
  path: Schema.String.annotate({ description: "Absolute path of the project directory." }),
}).annotate({ identifier: "Scans.RootInput" })
export interface RootInput extends Schema.Schema.Type<typeof RootInput> {}
export const RootRemoved = Schema.Struct({
  removed: Schema.Literal(true),
}).annotate({ identifier: "Scans.RootRemoved" })
export interface RootRemoved extends Schema.Schema.Type<typeof RootRemoved> {}
export const ProjectScanResult = Schema.Union([ProjectScanAccepted, ProjectScanSkipped]).annotate({
  identifier: "Scans.ProjectScanResult",
})
export type ProjectScanResult = typeof ProjectScanResult.Type
