# Design Document

## Overview

bellu-scan walks the files once and runs every engine on each file, so a single process cannot hand over the findings of the fast engines before the slow Code analysis engine is done. The server already runs bellu-scan once per Project_Scan and then one job per Kind that maps the shared report into findings. The design splits that one run into two Stages when Code analysis is part of the scan, and keeps everything after the report (mapping, upsert, resolve) as it is.

On the web side, every available Engine is checked by default, and auto-scan sends the saved Engine_Choice so the page and the automatic scan agree. The Scanners row and dock show the finding counts stored so far while a scan runs.

## Architecture

```mermaid
flowchart TD
    R[Projects.run] --> S1["Stage 1: bellu-scan --engines &lt;scan minus code, crypto&gt;"]
    S1 --> M1["SetRun(running, Summary(stage 1))<br/>counts show at once"]
    M1 --> J1["jobs for Covered_Kinds of stage 1<br/>findings stored, finding.updated"]
    J1 --> S2["Stage 2: bellu-scan --engines &lt;code, crypto, ai of the scan&gt;"]
    S2 --> J2["jobs for Kind code<br/>code findings stored"]
    J2 --> F["finish(succeeded, merged Summary)"]
```

The same flow in text:

```
Projects.run
 ├─ Stage 1: bellu-scan --engines <scan minus code, crypto>
 │    ├─ SetRun(running, Summary(stage 1))      counts show at once
 │    └─ jobs for Covered_Kinds of stage 1      findings stored, finding.updated
 └─ Stage 2: bellu-scan --engines <code, crypto, ai of the scan>
      ├─ jobs for Kind code                     code findings stored
      └─ finish(succeeded, merged Summary)
```

### Rejected alternative: `--stream`

`--stream` was considered and rejected: it emits findings before dedupe and inline or ignore-file suppression, and the findings store keeps the status of an existing finding on a later report, so a suppressed finding would stay open.

## Components and Interfaces

### Stage planning (`slice.go`)

```go
func planStages(kinds []scanners.Kind, engines []string) []stage
```

- `engines` are the Engines of the scan (the Engine_Choice, or every enabled Engine). `kinds` are the Kinds the scan stores (`KindsWithEngines` for a subset).
- Without `code` in `engines`, or when `engines` minus `code` and `crypto` is empty: one Stage with all `engines` and all `kinds`.
- Otherwise Stage 1 = `engines` − {code, crypto}; Stage 2 = `engines` ∩ {code, crypto, ai}. `ai` runs in both, since it feeds misconfiguration and ai_inventory (Stage 1) and code (Stage 2).
- A Kind is covered by a Stage when its Engines that are in the scan are all in that Stage. Kind code is covered by Stage 2 only; every other Kind by Stage 1 only, because no other Kind uses `code` or `crypto`.

### Coverage on reports (`coordinator.go`, `report.go`, `adapter.go`, `vulngaps.go`)

- `coordinator.go`: `ScanOptions` gets `Covers` and `Subset` (see Data Models). `Covers` is set for a Stage of a staged scan; `Subset` says the scan itself was an Engine_Choice subset. `ScanOptions.Partial()` counts `Engines` as a subset only when `Covers == nil || Subset`. A Stage of a Full_Scan is therefore not partial.
- `report.go`: `Report` keeps `covers` from the run. `Report.PartialFor(k)` is `Partial() || (covers != nil && !covers[k])`.
- `adapter.go`: `Adapter.Run` records `rep.PartialFor(a.kind)` instead of `rep.Partial()`. A job that joins a Stage run it is not covered by (another caller within the reuse window) then resolves nothing (Requirement 4.4).
- `vulngaps.go`: the vulnerability gap store uses `PartialFor(KindVulnerability)`.
- Stage 2 runs with `Force`, so it never reuses the Stage 1 report.

### Two-stage run (`projects.go`)

`Projects.run` plans the Stages and loops over them:

1. Set the progress range of the scan (`0..35`, then `35..100`; `0..100` for one Stage).
2. `ScanWith` with the Stage's engines and `Covers`; Stage 2 forced.
3. For a Stage before the last, `SetRun(running, Summary)` right after the report, before the jobs, so the browser's refresh on the jobs' `job.updated` events sees the counts.
4. Enqueue and wait for the Stage's Covered_Kinds, as today.
5. Any failure ends the scan as failed (see Error Handling).

The final Summary is built by `summarizeStages` (see Data Models).

### Progress (`projects.go`, `cmd/bellu/belluscan.go`)

- `projects.go`: `OnProgress` maps a percent `v` to `lo + v*(hi-lo)/100` using the `projectScan` range, stores it, and returns the mapped line. Percent already never decreases in `ApplyProgress`.
- `cmd/bellu/belluscan.go`: publishes the returned line on the `scan.progress` event, so both the per-scan stream and the bus show one bar.

### Web (`web/packages/app/src/scanners`)

- `engine-logic.ts`: `selectedEngines(undefined, available)` returns every available Engine. `SLOW` stays for the tag.
- `engine-choice.ts`: exports `savedEngines(path, storage?)`, re-exported from `store.ts`.
- `open-scan.ts`: takes an optional `engines(dir)` input and sends it when non-empty.
- `shell-open-scan.ts`: passes `engines`, defaulting to `savedEngines(dir)`, so auto-scan on project add and session start sends the saved choice.
- Dock and row: `rowSummary` already reads `severity` while running. The dock's Findings section shows the counts while busy with the label "Found so far", and the row chip's hover card says "So far" instead of "Last scan" while busy.

## Data Models

### `stage` (`slice.go`)

```go
type stage struct {
    Engines []string        // --engines of this Stage
    Kinds   []scanners.Kind // Covered_Kinds, in the order of kinds
}
```

### `ScanOptions` new fields (`coordinator.go`)

| Field | Type | Meaning |
|---|---|---|
| `Covers` | `[]scanners.Kind` | Covered_Kinds of this Stage; nil for an unstaged scan |
| `Subset` | `bool` | the scan itself was an Engine_Choice subset |

### `Report.covers` (`report.go`)

`covers map[Kind]bool`, copied from `ScanOptions.Covers` of the run. Nil means the report covers every Kind.

### `projectScan` progress range (`projects.go`)

`projectScan` holds `lo, hi int` under `Projects.mu`: `0..35` for Stage 1, `35..100` for Stage 2, `0..100` for a single Stage.

### Run_Summary merge rules (`summarizeStages`)

- Tool versions: from the last report.
- Engine statuses: merged by name; a failed status wins, then the later Stage.
- Severity: counted from each Stage only for findings of its Covered_Kinds.
- Warnings and skipped files: concatenated without exact duplicates.
- Mode and partial: from the scan options.

### Browser Engine_Choice

`localStorage["security-scanners.engines"]` holds `Record<path, string[]>`. A missing path means every engine.

## Correctness Properties

*A property is a characteristic or behavior that should hold true across all valid executions of a system-essentially, a formal statement about what the system should do. Properties serve as the bridge between human-readable specifications and machine-verifiable correctness guarantees.*

### Property 1: Stage coverage is exact

*For any* set of scan Engines and Kinds, `planStages` covers every Kind of the scan in exactly one Stage, and every Engine of the scan runs in some Stage.

**Validates: Requirements 4.1, 3.1**

### Property 2: Partial flags follow the scan and the coverage

*For any* scan options and Kind, a Stage of a Full_Scan is not partial, a Stage of a user Engine_Choice subset is partial, and a report is `PartialFor` every Kind it does not cover.

**Validates: Requirements 4.2, 4.3, 4.4**

### Property 3: Final summary counts each finding once

*For any* set of Stage reports, the severity counts of `summarizeStages` equal the counts of each Stage's findings restricted to that Stage's Covered_Kinds, so no finding is counted twice.

**Validates: Requirements 5.2**

### Property 4: Scaled progress is monotonic and bounded

*For any* non-decreasing sequence of percent values per Stage, the mapped progress never decreases, stays within [0, 100], lies in 0–35 during Stage 1 and in 35–100 during Stage 2.

**Validates: Requirements 5.3**

### Property 5: Default selection is every available Engine

*For any* list of available Engines, `selectedEngines(undefined, available)` equals that list.

**Validates: Requirements 1.1**

## Error Handling

- **Stage 1 fails:** the Project_Scan is marked failed and Stage 2 does not run.
- **Stage 2 fails:** the Project_Scan is marked failed; findings stored from Stage 1 stay, and `finish` with no Summary keeps the stored Stage 1 summary.
- **Shutdown during a scan:** the scan is marked failed.
- **Content digest:** recorded only when a Full_Scan succeeds, as before.

## Testing Strategy

Unit tests cover specific examples and error paths; property tests cover the pure logic across generated inputs. Go property tests use `rapid`, web property tests use `fast-check` with vitest (`vitest --run`). Each property test runs at least 100 iterations, implements one property, and carries the tag `Feature: live-scan-findings, Property {number}: {property_text}`.

### Go

- `planStages`: table tests for each rule, and a property test that every Kind is covered by exactly one Stage and every Engine of the scan runs in some Stage (Property 1).
- `Report.PartialFor` and `ScanOptions.Partial` tables, plus Property 2.
- `summarizeStages`: Property 3, plus examples for status and warning merges.
- Progress mapping: Property 4.
- `Projects`: a fake bellu-scan that records `--engines` per run; assert two runs in order, Stage 2 forced, the mid-scan summary while running, the merged final summary, failure in either Stage, and scaled progress.

### Web

- Default selection tests and Property 5.
- `savedEngines`.
- The auto-scan request body (saved choice sent; no `engines` when none is saved).
- The dock's "Found so far" state.
