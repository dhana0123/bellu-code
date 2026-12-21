# Requirements: Secure Build and Secure Plan

## Introduction

Bellu Code is a security-first coding agent. Its users should not have to switch to a separate "secure" agent to get secure work. This feature makes the existing Build and Plan agents secure by default and presents them as **Secure Build** and **Secure Plan**. Every agent gets read-only access to the project's **findings**, **BOM (SBOM)** and **knowledge graph**. Secure Build can also move a finding through its lifecycle as it works on it, and the Findings page shows each change as it happens. No new agent is added.

## Glossary

- **Findings**: security problems the scanners found, stored by `internal/findings` and shown on the Findings page.
- **Finding lifecycle**: the statuses `open`, `in_progress`, `resolved`, `ignored` and `accepted_risk`.
  - From `open` or `in_progress`, a user or agent may move a finding to the other of the two, or to `ignored` or `accepted_risk` with a reason.
  - `resolved` is set only by a rescan that no longer reports the finding (`ResolveMissing`). It is never set directly.
- **SBOM**: the package inventory of a scanned project (`internal/scanners/sbomstore`), shown on the BOM page.
- **Knowledge graph**: the local Bellu graph engine (`internal/graph`, code graph and cloud entities) and its read tools.
- **Seek**: the existing subagent that looks up known CVEs and their fix commits for a set of weaknesses.
- **Asset id**: the repository target id of a project folder (`belluscan.TargetID(root)`).
- **Security tools**: the new built-in tools `findings`, `sbom` and `graph`.
- **Agent id and label**: the id is the stable name in config, sessions and the API (`build`, `plan`). The label is the name the UI shows.

## Requirements

### Requirement 1: No separate secure agent; secure names

**User story:** As a user, I want Build and Plan to be secure on their own, under names that say so, so that I do not have to pick a special agent.

#### Acceptance criteria

1. THE agent list SHALL contain the primary agents `build` and `plan` and the subagents `general`, `explore` and `seek`. It SHALL contain no agent named `secure`.
2. THE agent ids `build` and `plan` SHALL stay unchanged, so existing configs and sessions keep working.
3. THE UI SHALL label `build` as **Secure Build** and `plan` as **Secure Plan** everywhere an agent name is shown:
   - the composer agent chip and agent picker,
   - the plus menu,
   - the session header and timeline,
   - Settings and Customize.
4. THE API SHALL return the label in the agent entry (`label`), and the UI SHALL use it with a fallback to the id.
5. THE agent colors SHALL stay the same: Secure Build green, Secure Plan blue, others purple or cyan.

### Requirement 2: Secure Build uses seek for building and fixing

**User story:** As a user, I want Secure Build to check known vulnerabilities whenever it writes or fixes code, so that new code and fixes avoid repeating known mistakes.

#### Acceptance criteria

1. BEFORE writing or changing security-sensitive code, THE Secure Build agent SHALL start the seek subagent and apply the fixes and checks it reports. Security-sensitive code means input handling, queries, shell commands, file paths, templates and HTML, deserialisation, auth and sessions, crypto, parsers, and memory and bounds.
2. WHEN fixing a bug or a finding, THE Secure Build agent SHALL first start seek with the root cause of that bug or finding. It SHALL then make its fix follow the fix commits seek reports, so the fix closes the hole instead of masking it.
3. WHEN seek is not on offer, THE Secure Build agent SHALL review the code itself and say so in its answer.
4. THE Secure Build agent SHALL check the open findings of the files it changes, using the `findings` tool. It SHALL NOT leave a finding it introduced or touched open without saying so.
5. WHEN a change touched security-sensitive code, THE Secure Build agent SHALL end its answer with a short "Security" note: what it checked, which findings it worked on, and what it could not verify.

### Requirement 3: Secure Build updates finding status as it works

**User story:** As a user, I want the Findings page to show what the agent is doing about each finding, so that I can follow its progress without reading the chat.

#### Acceptance criteria

1. WHEN Secure Build starts working on a finding, it SHALL set the finding to `in_progress` with a reason that names the session, using `findings update`.
2. WHEN Secure Build finishes a fix, it SHALL request a rescan of the project with `findings rescan`. The rescan moves the finding to `resolved` only if the scanner no longer reports it. THE agent SHALL NOT claim a finding is resolved before the rescan says so.
3. WHEN the rescan still reports the finding, THE finding SHALL stay `in_progress`, and the agent SHALL say so.
4. WHEN Secure Build decides a finding is a false positive or an accepted risk, it SHALL first ask the user with the question tool. Only after the user agrees SHALL it set `ignored` or `accepted_risk`, with the user's reason.
5. THE `findings update` operation SHALL accept only the transitions the findings store allows (Glossary), and only `open`, `in_progress`, `ignored` and `accepted_risk`. It SHALL record the actor as `agent:<session id>`.
6. EACH status change SHALL ask the user for permission the first time, like other write tools. The user SHALL be able to allow it always for the project. A plan agent SHALL never be offered `update` or `rescan`.
7. THE server SHALL publish a `finding.updated` event for each status change and rescan result.
8. THE Findings page SHALL refresh the changed rows and the open detail tab without a reload.

### Requirement 4: Secure Plan

**User story:** As a user, I want plans to include security from the start, so that the build step does not discover risks later.

#### Acceptance criteria

1. THE Secure Plan agent SHALL read the project's open findings and the SBOM of the affected area before planning.
2. WHEN the planned work touches security-sensitive code, or fixes a bug or finding, THE Secure Plan agent SHALL hand it to the seek subagent and use the CVEs and fixes it reports.
3. THE plan SHALL include a "Security" section that lists:
   - the weaknesses the change could introduce,
   - the findings it fixes or must not worsen, by id,
   - the checks or tests that prove each one.
4. THE Secure Plan agent SHALL stay read-only. It SHALL get the read operations of the security tools, and SHALL NOT get `findings update` or `findings rescan`.

### Requirement 5: Findings tool

**User story:** As an agent, I want to read and progress the project's security findings, so that I can fix them and avoid repeating them.

#### Acceptance criteria

1. THE `findings` tool SHALL offer these operations:
   - `list`, with filters `severity`, `status`, `type`, `search` and `limit`;
   - `get`, with an `id`;
   - `update`, with `id`, `status` and `reason`;
   - `rescan`, with no arguments.
   `update` and `rescan` are write operations.
2. WHEN `asset_id` is not given, THE tool SHALL default to the asset id of the session's project folder, including a worktree session's folder.
3. THE `get` operation SHALL return the finding's description, evidence (file, line, excerpt), severity, status and status history.
4. ALL text the tool returns SHALL pass through the platform redaction.
5. WHEN findings are disabled or the project was never scanned, THE tool SHALL return a short message that names the cause and suggests a scan. It SHALL NOT fail the turn.

### Requirement 6: SBOM tool

**User story:** As an agent, I want to read the project's packages and their known vulnerabilities, so that I can choose safe dependency versions.

#### Acceptance criteria

1. THE `sbom` tool SHALL return the latest SBOM summary of the project: package count, ecosystems and licenses. It SHALL also return the packages, filtered by `search` (name or purl), with a `limit`.
2. WHEN the filter names one package and the CVE database is installed, THE tool SHALL list that package's known vulnerabilities with id, severity, fixed versions and KEV flag.
3. WHEN `asset_id` is not given, THE tool SHALL default to the session's project.
4. WHEN no SBOM exists, THE tool SHALL say so and suggest a scan.

### Requirement 7: Knowledge graph tool

**User story:** As an agent, I want to query the knowledge graph, so that I can see how code, packages and resources connect and what a change affects.

#### Acceptance criteria

1. THE `graph` tool SHALL expose these read operations:
   - `describe_schema`
   - `find_entities`
   - `get_entity`
   - `get_neighbors`
   - `find_path`
   - `impact_of`
   - `reachable_vulns`
   - `blast_radius`
2. THE `graph` tool SHALL NOT expose any write operation. `annotate_entity` SHALL be refused.
3. WHEN the graph engine is not ready, THE tool SHALL not be offered. A call made anyway SHALL return "the knowledge graph is not available".

### Requirement 8: Every agent gets the tools

**User story:** As a user, I want every agent, including subagents, to share the same security context.

#### Acceptance criteria

1. THE read operations of the security tools SHALL be offered to these agents: build, plan, general, explore and seek.
2. THE read operations SHALL run without a permission prompt.
3. THE write operations (`findings update` and `rescan`) SHALL be offered to build and general only. They SHALL ask for permission as stated in 3.6.
4. THE security tools SHALL appear in the context breakdown, and each SHALL have a tool guidance note.
