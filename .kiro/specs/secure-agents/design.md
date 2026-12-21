# Design: Secure Build and Secure Plan

## Overview

The feature has four parts:

1. **Names.** The agent ids stay `build` and `plan`. The API adds a `label` to each agent entry: "Secure Build" and "Secure Plan". The web app shows the label wherever it shows an agent.
2. **Prompts.** Add a Security section to `prompts/build.txt` and `prompts/plan.txt`, and a short note to `general.txt`. In Build, seek is used both when writing security-sensitive code and when fixing a bug or a finding, and the section describes the finding workflow.
3. **Tools.** Add three built-in tools: `findings` (read, plus the write operations `update` and `rescan`), `sbom` (read) and `graph` (read). They reach the stores and the graph engine through a host interface implemented in `cmd/bellu`.
4. **Live Findings page.** Status changes and rescans publish `finding.updated` on the event bus. The Findings page reloads the affected rows and the detail tab when that event arrives.

## Architecture

```mermaid
flowchart LR
  A[Agent turn] --> F[tool.Findings]
  A --> S[tool.SBOM]
  A --> G[tool.Graph]
  F & S & G --> H[tool.SecurityHost]
  H -.cmd/bellu.-> C[securityHost]
  C -->|read| M[(graph.ConnectMCP<br/>read-role in-process session)]
  C -->|update| FS[findings.Store.SetStatus]
  C -->|rescan| P[belluscan Projects.Submit]
  FS & P --> B[event bus: finding.updated]
  B --> W[Findings page<br/>refresh rows + detail]
```

## Agent label

- Add `Label string` to `agent.Agent`. The built-ins set it to `Secure Build` and `Secure Plan`, and config can override it with `agents.<name>.label`.
- `GET /api/agent` returns `label`. This changes the OpenAPI document and the generated client.
- Web: add `agentLabel(a)` in `composer/agent-icon.tsx`, returning the label or a capitalised id. Use it in:
  - `AgentPicker` (chip and items),
  - `PlusMenu`,
  - the session header and timeline agent badge,
  - the Settings and Customize agent lists.

## Tools (internal/core/tool/security.go)

```go
type SecurityHost interface {
	Available(kind string) bool // "findings" | "sbom" | "graph"
	Call(ctx context.Context, req SecurityCall) (text string, isError bool)
}
type SecurityCall struct {
	Kind, Op  string          // tool and operation
	Root      string          // session project folder (worktree aware)
	SessionID string
	Args      json.RawMessage
}
```

- Each tool has one schema with an `op` enum and the fields of that op. `Offered()` returns `host != nil && host.Available(kind)`.
- Each tool implements `Rooted`.
- **Permissions:** each tool has one permission key. The `findings` tool's `Target()` returns:
  - `Target{Kind: TargetName, Value: "read"}` for `list` and `get`;
  - `Target{Kind: TargetName, Value: "update"}` for `update`;
  - `Target{Kind: TargetName, Value: "rescan"}` for `rescan`.
  Agent rules are pattern rules on the `findings` key: `{"read": allow, "*": ask}` for build and general, and `{"read": allow, "*": deny}` for plan, explore and seek. Plan therefore never sees a write op succeed. The guidance note also tells read-only agents that update and rescan are not theirs.
- `sbom` and `graph` are read-only. Their target is `TargetName` with their name, and every agent has an allow rule for them.

## cmd/bellu securityHost

- The host is late-bound over `fnd *findingsWiring`, `engine graph.Engine` and the scan projects service, which are opened after `tool.Builtins` in `serve.go`. Fields are guarded by a mutex.
- **Read ops** go through one cached `graph.ConnectMCP(ctx, engine)` session, which is reopened when the engine changes:
  - `findings list` → `security_list_findings` with `asset_id = TargetID(root)` by default.
  - `findings get` → `security_get_finding`.
  - `sbom` → `security_get_sbom`, then `query_cve` per package when one package is named.
  - `graph <op>` → the graph tool of the same name. The mapping is an allow-list, so `annotate_entity` can never be reached.
- **`findings update`** calls `fnd.store.SetStatus(ctx, id, to, findings.Actor{ID: "agent:" + sessionID}, reason, nil)`.
  - The host rejects `resolved`.
  - The store's own `allowed` check enforces the lifecycle and returns an `InvalidError`, which the host turns into an error result.
  - The host checks that the finding's asset is the session's project, so an agent cannot change another project's findings.
- **`findings rescan`** submits a project scan for `root` with the project's selected engines. It is the same call as the Scanners page Scan button.
  - It returns `{scan_id, status: "queued"}`.
  - The agent can poll with `findings list status=in_progress`. When the scan ends, `ResolveMissing` resolves fixed findings.
- **Events:** a goroutine reads `fnd.store.Subscribe()` and publishes `finding.updated {ids, asset_id}` on the core event bus, coalesced every 250 ms. This covers agent updates, user updates and rescans, so the page needs no polling.

## Web: live Findings page

- In `findings/page.tsx`, listen to `finding.updated`. When the event's asset matches the current filter or none is set:
  - call `store.load(filters())` without the loading flash;
  - if the open finding's id is in `ids`, reload its detail tab.
- Status badges already render from row data, so nothing else changes.

## Prompts

- **Build.** The Security section covers Requirements 2.1 to 2.5 and 3.1 to 3.4. The text is in the requirements.
- **Plan.** The Security section covers Requirements 4.1 to 4.3.
- **General.** "Use the findings, sbom and graph tools for security context; do not change finding status unless the task asks."

## Error handling

| Case | Result |
|---|---|
| Feature off or store missing | Tool not offered. A forced call returns "findings are not enabled on this server". |
| Never scanned | A normal result: "No findings for this project yet. Run a scan from Scanners or call findings rescan." |
| Disallowed transition, or `resolved` | Error result naming the allowed next statuses. |
| Finding of another project | Error result: "finding belongs to another project". |
| Graph not ready | Tool not offered. A forced call returns "the knowledge graph is not available". |

## Testing

- **securitymcp:** asset and search filters, `get_finding` redaction, SBOM search.
- **facade:** `ConnectMCP` lists the read tools, and `annotate_entity` fails with the read role.
- **core/tool:** with a fake host, test:
  - offered flags;
  - op to target mapping (read, update, rescan);
  - the root is passed through for a worktree.
- **core/agent:**
  - tool lists and guidance;
  - the plan rules deny `findings` update and rescan, checked with `permission.Evaluate`;
  - the build rules ask for update and allow read;
  - the Build and Plan prompts contain their Security sections;
  - the built-in labels.
- **cmd/bellu host:**
  - `update` rejects `resolved` and other projects' findings, and records the agent actor;
  - `rescan` submits for the session root;
  - store changes publish `finding.updated`.
- **Web:**
  - `agentLabel` and the picker and chip show "Secure Build";
  - the Findings page reloads when `finding.updated` arrives.
