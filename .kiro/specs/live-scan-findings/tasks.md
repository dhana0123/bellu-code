# Implementation Plan

## Overview

The web side checks every available Engine by default and sends the saved Engine_Choice on auto-scan. The server splits a Project_Scan that includes Code analysis into two Stages: Stage 1 runs the fast Engines and stores their findings at once, and Stage 2 runs `code` and `crypto` (plus `ai`). Coverage flags keep a Stage from resolving findings of Kinds it does not cover. The final summary merges both Stages, progress is scaled across them, and the UI shows the counts stored so far while a scan runs. Go property tests use `rapid`; web property tests use `fast-check` with `vitest --run`.

## Tasks

- [x] 1. Every engine checked by default
  - [x] 1.1 Default selection is every available engine
    - `engine-logic.ts` `selectedEngines`: no stored choice returns `available`; keep `SLOW` for the tag
    - Update `test/scanners-engines.property.test.ts`, `test/scanners-store.test.ts` and `test/scanners-start.test.ts`
    - _Requirements: 1.1, 1.2, 1.3_
  - [x]* 1.2 Write property test for default selection
    - **Property 5: Default selection is every available Engine**
    - **Validates: Requirements 1.1**
    - Covered in `test/scanners-engines.property.test.ts`
  - [x] 1.3 Auto-scan sends the saved choice
    - `src/scanners/engine-choice.ts`: export `savedEngines(path, storage?)`, re-exported from `store.ts`
    - `open-scan.ts`: optional `engines(dir)` input, sent when non-empty
    - `shell-open-scan.ts`: passes `engines`, defaulting to `savedEngines(dir)`
    - Tests in `src/scanners/open-scan.test.ts`
    - _Requirements: 2.1, 2.2_

- [x] 2. Stage planning and coverage
  - [x] 2.1 `planStages` in `slice.go` with table tests
    - Tests in `internal/scanners/belluscan/stages_test.go`
    - _Requirements: 3.1, 3.2, 4.1_
  - [x]* 2.2 Write property test for `planStages`
    - **Property 1: Stage coverage is exact**
    - **Validates: Requirements 4.1, 3.1**
    - Covered in `internal/scanners/belluscan/stages_test.go`
  - [x] 2.3 `ScanOptions.Covers`, `ScanOptions.Subset`, `Report.PartialFor`; adapter and vuln gaps use `PartialFor`
    - _Requirements: 4.2, 4.3, 4.4_
  - [x]* 2.4 Write property test for partial flags
    - **Property 2: Partial flags follow the scan and the coverage**
    - **Validates: Requirements 4.2, 4.3, 4.4**
    - Covered by `TestStagePartialAndCoverage` in `internal/scanners/belluscan/stages_test.go`

- [x] 3. Two-stage project scan
  - [x] 3.1 `Projects.run` loops over Stages; Stage 2 forced; mid-scan `SetRun(running, Summary)`; failure handling
    - _Requirements: 3.3, 3.4, 3.5, 3.6, 4.5, 5.1_
  - [x] 3.2 `summarizeStages` merged final summary
    - Tool versions from the last report; failed engine status wins, then the later Stage; severity counted per Stage for its Covered_Kinds only; warnings and skipped files concatenated without exact duplicates
    - _Requirements: 5.2_
  - [ ]* 3.3 Write property test for `summarizeStages`
    - **Property 3: Final summary counts each finding once**
    - **Validates: Requirements 5.2**
    - Add examples for engine status and warning merges
  - [x] 3.4 Scaled progress in `OnProgress`, published line from `cmd/bellu/belluscan.go`
    - Map percent `v` to `lo + v*(hi-lo)/100` with ranges `0..35`, `35..100`, or `0..100` for one Stage
    - _Requirements: 5.3_
  - [ ]* 3.5 Write property test for scaled progress
    - **Property 4: Scaled progress is monotonic and bounded**
    - **Validates: Requirements 5.3**
  - [x] 3.6 Tests with a fake bellu-scan that records `--engines`
    - Assert two runs in order, Stage 2 forced, the mid-scan summary while running, the merged final summary, failure in either Stage, and scaled progress
    - _Requirements: 3.1, 3.2, 3.3, 3.4, 3.5, 3.6, 5.1, 5.2, 5.3_

- [x] 4. Live counts in the UI
  - [x] 4.1 Dock Findings section and row hover card show counts while running, marked "so far"
    - Dock label "Found so far" while busy; row chip hover card says "So far" instead of "Last scan" while busy
    - _Requirements: 5.4, 5.5_

- [x] 5. Checkpoint - Ensure all tests pass
  - Run `go test ./internal/scanners/...`, `go vet`, web typecheck and scanner tests (`vitest --run`); ask the user if questions arise.

## Task Dependency Graph

```json
{
  "waves": [
    { "id": 0, "tasks": ["1.1", "2.1", "4.1"] },
    { "id": 1, "tasks": ["1.2", "1.3", "2.2", "2.3"] },
    { "id": 2, "tasks": ["2.4", "3.1"] },
    { "id": 3, "tasks": ["3.2"] },
    { "id": 4, "tasks": ["3.3", "3.4"] },
    { "id": 5, "tasks": ["3.5"] },
    { "id": 6, "tasks": ["3.6"] }
  ]
}
```

## Notes

- Tasks marked with `*` are optional and can be skipped for a faster MVP.
- Tasks 1 and 2 are done: the code exists and its tests pass, including Properties 1, 2 and 5.
- Sub-tasks were renumbered to place each property test next to the code it checks: the old 1.2 is now 1.3, the old 2.2 is now 2.3, the old 3.3 is now 3.4, and the old 3.4 is now 3.6.
- Each property test runs at least 100 iterations and carries the tag `Feature: live-scan-findings, Property {number}: {property_text}`.
- Each task references specific requirements for traceability.
