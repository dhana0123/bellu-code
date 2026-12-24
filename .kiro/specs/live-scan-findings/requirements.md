# Requirements Document

## Introduction

Two changes to project scans.

1. **Every engine runs by default.** Today the Scanners page leaves Code analysis unchecked for a project until the user ticks it, while auto-scan (on project add or session start) runs every engine anyway. After this change every available engine is checked until the user unchecks it, and auto-scan uses the same saved choice.
2. **Findings appear while the scan runs.** Today bellu-scan runs all engines in one process and the server stores findings only after the process exits, so the slow Code analysis engine holds back the findings of every fast engine (secrets, infrastructure as code, vulnerabilities, SBOM). After this change a scan that includes Code analysis runs in two stages: the fast engines first, whose findings are stored at once, then Code analysis. The user sees the fast findings on the Findings page and the Scanners page while Code analysis is still running.

The work is in the Go server (`internal/scanners/belluscan`, `cmd/bellu/belluscan.go`) and the web app (`web/packages/app/src/scanners`). bellu-scan itself is not changed.

## Glossary

- **Engine**: one bellu-scan engine: `secrets`, `iac`, `crypto`, `vuln`, `sbom`, `ai`, `code`.
- **Kind**: one bellud scanner kind (secret, misconfiguration, code, …). Each Kind is fed by one or more Engines (`kindEngines` in `slice.go`) and stored by one scanner job.
- **Code_Engines**: the Engines that feed Kind code: `code`, `crypto`, `ai`.
- **Engine_Choice**: the engines a user checked for one project path, saved in the browser under `security-scanners.engines`.
- **Project_Scan**: one scan of one root started by `Projects.SubmitWith`, with one scan id.
- **Stage**: one bellu-scan run inside a Project_Scan, with its own engine list and the Kinds it covers.
- **Covered_Kind**: a Kind whose engines in this Project_Scan all run in the same Stage. Its findings are stored from that Stage only.
- **Full_Scan**: a Project_Scan that is not partial: mode full or incremental, no baseline, and no Engine_Choice subset.
- **Run_Summary**: the summary stored on the root (`Summarize`): severity counts, engine statuses, warnings, versions.

## Requirements

### Requirement 1: Every engine checked by default

**User Story:** As a user, I want every engine to run unless I turn it off, so that a scan finds everything without extra setup.

#### Acceptance Criteria

1. WHEN a project has no saved Engine_Choice, THE Scanners page SHALL check every available Engine, including Code analysis.
2. WHEN the user unchecks or checks an Engine, THE Scanners page SHALL save the Engine_Choice for that project path and use it for later scans.
3. THE Scanners page SHALL keep the "slow" tag on Code analysis.

### Requirement 2: Auto-scan uses the saved choice

**User Story:** As a user, I want automatic scans to respect the engines I turned off, so that the page and the automatic scan agree.

#### Acceptance Criteria

1. WHEN auto-scan starts a scan for a directory that has a saved, non-empty Engine_Choice, THE Bellu_App SHALL send that Engine_Choice as `engines`.
2. WHEN the directory has no saved Engine_Choice, THE Bellu_App SHALL send no `engines`, so the server runs every enabled Engine.

### Requirement 3: Fast findings first

**User Story:** As a user, I want findings from the fast engines while Code analysis runs, so that I can start fixing without waiting for the whole scan.

#### Acceptance Criteria

1. WHEN a Project_Scan includes `code` and at least one Engine outside the Code_Engines, THE server SHALL run it as two Stages: Stage 1 with every Engine of the scan except `code` and `crypto`; Stage 2 with the Code_Engines of the scan.
2. WHEN a Project_Scan does not include `code`, or includes only Code_Engines, THE server SHALL run one Stage, as before.
3. WHEN Stage 1 ends, THE server SHALL store the findings of its Covered_Kinds before Stage 2 starts.
4. THE root SHALL stay `running` until the last Stage ends.
5. IF Stage 1 fails, THEN THE server SHALL mark the Project_Scan failed and not run Stage 2.
6. IF Stage 2 fails, THEN THE server SHALL mark the Project_Scan failed and keep the findings stored from Stage 1.

### Requirement 4: Findings stay correct

**User Story:** As a user, I want staged scans to store and close findings exactly as a single scan does.

#### Acceptance Criteria

1. THE server SHALL store each Kind of a Project_Scan from exactly one Stage, the one where it is a Covered_Kind.
2. WHEN the Project_Scan is a Full_Scan, THE server SHALL resolve missing findings of a Covered_Kind after the Stage that covers it, as a single full scan does.
3. WHEN the Project_Scan is partial (diff, staged, baseline or an Engine_Choice subset), THE server SHALL not resolve findings, as before.
4. WHEN a scanner job reads a Stage report for a Kind the Stage does not cover, THE server SHALL treat that report as partial for the Kind, so it resolves nothing.
5. THE server SHALL record the content digest only when a Full_Scan succeeds, as before.

### Requirement 5: Live counts and one progress bar

**User Story:** As a user, I want the finding counts and the progress bar to move during the scan.

#### Acceptance Criteria

1. WHEN Stage 1 ends, THE server SHALL store a Run_Summary of Stage 1 on the root while it stays `running`.
2. WHEN the last Stage ends, THE server SHALL store a Run_Summary that counts each finding once, merges engine statuses by name and merges warnings.
3. THE server SHALL map Stage 1 progress to 0–35 % and Stage 2 progress to 35–100 % of the scan, for the stored progress and the `scan.progress` events.
4. WHILE a scan runs and its root has finding counts, THE Scanners row and dock SHALL show them, marked as found so far.
5. THE Findings page SHALL show stored findings while the scan runs (it already refreshes on `finding.updated`).
