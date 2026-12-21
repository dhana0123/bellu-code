# Implementation Plan: Secure Build and Secure Plan

## Overview

The work goes in this order: backends, core tools, server wiring, agents and prompts, then the web app. All paths are relative to `/home/ubuntu/bellu-code-next`. Run `go test` for each package as you go.

## Tasks

- [x] 1. Read-only backends
  - [x] 1.1 Extend `internal/securitymcp`
    - `security_list_findings`: add `asset_id` and `search`
    - Add `security_get_finding`
    - `security_get_sbom`: add `search`
    - Add table tests
    - _Requirements: 5.1, 5.3, 5.4, 6.1_
  - [x] 1.2 Add `facade.ConnectMCP` and the `graph.ConnectMCP` re-export
    - Read-role session with the extras
    - Test: tools listed, `annotate_entity` refused
    - _Requirements: 7.1, 7.2_

- [x] 2. Core tools (`internal/core/tool/security.go`)
  - [x] 2.1 Add the `SecurityHost` and `SecurityCall` types and the `findings`, `sbom` and `graph` tools
    - Schemas use an `op` enum
    - `Target` is read, update or rescan for `findings`
    - Each tool implements `Offerer` and `Rooted`
    - _Requirements: 5.1, 5.2, 6.3, 7.3_
  - [x] 2.2 Add a `Builtin.Security` field and register the tools
    - Add the names to `BuiltinNames` and `Builtins()` in the same order
    - _Requirements: 8.1_
  - [x] 2.3 Write unit tests with a fake host
    - _Requirements: 5.5, 7.3_

- [x] 3. Server wiring (`cmd/bellu`)
  - [x] 3.1 Add `securityHost`
    - Read ops go through the cached MCP session, with `asset_id` defaulting from `TargetID(root)`
    - `annotate_entity` is excluded by the allow-list
    - _Requirements: 5.2, 6.2, 7.2_
  - [x] 3.2 Add `findings update` through `findings.Store.SetStatus`
    - Use actor `agent:<session>`
    - Reject `resolved` and findings of other projects
    - _Requirements: 3.1, 3.4, 3.5_
  - [x] 3.3 Add `findings rescan`
    - Submit a project scan for the session root with the selected engines
    - _Requirements: 3.2, 3.3_
  - [x] 3.4 Publish `finding.updated` from `findings.Store.Subscribe`, coalesced every 250 ms
    - Declare the event in the event contract and regenerate the client
    - _Requirements: 3.7_
  - [x] 3.5 Set `builtins.Security` in `serve.go`, and bind `fnd`, `engine` and the scan projects after they open
  - [x] 3.6 Write host tests
    - `update` checks, `rescan` target, event publish, nil `fnd` and nil engine
    - _Requirements: 3.5, 5.5, 6.4_

- [x] 4. Agents
  - [x] 4.1 Add `Agent.Label`
    - Built-ins: "Secure Build" and "Secure Plan"
    - Config `agents.<name>.label`
    - `GET /api/agent` returns `label`
    - Regenerate the OpenAPI document and the client
    - _Requirements: 1.2, 1.4_
  - [x] 4.2 Update the tool lists and rules
    - Add the tools to `DefaultTools` and `guidance`
    - `findings` pattern rules: build and general get `{read: allow, *: ask}`; plan, explore and seek get `{read: allow, *: deny}`
    - Allow `sbom` and `graph` for every agent
    - _Requirements: 3.6, 4.4, 8.1, 8.2, 8.3_
  - [x] 4.3 Add the Security sections
    - Build: seek for building and fixing, plus the finding workflow
    - Plan: findings, SBOM and seek, plus a Security section in the plan
    - General: a short note
    - _Requirements: 2.1 to 2.5, 3.1 to 3.4, 4.1 to 4.3_
  - [x] 4.4 Update tests
    - `context_test`, `codemode_test`, the `agents_property_test` explore set and `seek_test`
    - Permission evaluation for plan and build
    - Prompt content and labels
    - _Requirements: 1.1, 4.4, 8.3_

- [x] 5. Web app
  - [x] 5.1 Add `agentLabel()`
    - Use it in the agent chip and picker, the plus menu, the session header and timeline, and Settings and Customize
    - _Requirements: 1.3, 1.5_
  - [x] 5.2 Refresh the Findings page on `finding.updated`
    - Reload the rows and the open detail tab without a loading flash
    - _Requirements: 3.8_
  - [x] 5.3 Add web tests
    - Label rendering
    - The Findings page reloads on the event
    - _Requirements: 1.3, 3.8_

- [ ] 6. Checkpoint
  - Run `go vet ./... && go test ./internal/... ./cmd/...`, and the web typecheck and vitest
  - Rebuild and restart the server
  - Check that the composer shows "Secure Build" and that `/api/agent` lists no `secure`
  - In a scanned project, ask Secure Build to fix a finding. Check that the finding turns `in_progress` live on the Findings page, then `resolved` after its rescan.
