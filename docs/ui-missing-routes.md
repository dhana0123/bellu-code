# UI missing routes

Compares the API calls made by each old Reference_Repo screen (`packages/app/src/<screen>`) with the routes in `web/packages/client/src/gen/operations.ts` (generated from `api/openapi.json`). Per Requirement 15.2, screens with missing routes are listed here and are not built.

Status values: **present** (route exists in operations.ts), **missing** (no matching route), **n/a** (no server call).

Operations.ts currently covers: agent, codegraph.build, config, credential, event, experimental.graph.* (changes, diff, entity, find, history, intelStatus, lenses, neighbors, overlay, schema, slice, status), info, mcp.list, message.list, model.list, permission, provider.list, session.*, skill.list.

| Screen | Route the old screen needs | Status |
| --- | --- | --- |
| security-overview | `experimental.overview.categories` (category counts) | missing |
| security-graph | `experimental.graph.lenses` -> `/api/experimental/graph/lenses` | present |
| security-graph | `experimental.graph.slice` -> `/api/experimental/graph/slice` | present |
| security-graph | `experimental.graph.overlay` -> `/api/experimental/graph/overlay` | present |
| security-issues | `experimental.issues.get` (list issues) | missing |
| security-issues | `experimental.issues.setStatus` (change issue status) | missing |
| security-issues | `experimental.rules.compliance` | missing |
| customize | none found; the `customize/forms` directory has no server calls of its own (uses config/skill/mcp/agent from other screens) | n/a (config.get/update, skill.list, agent.list, mcp.list present) |
| providers | `provider.list` -> `/api/provider`, `model.list` -> `/api/model` | present |
| providers | `credential.remove` -> `DELETE /api/credential/{provider}` | present |
| providers | `connection.status` (client-side connection state, not a route) | n/a |
| providers | `integration.connect.key`, `integration.connect.external` | missing |
| providers | `integration.oauth.connect`, `.complete`, `.cancel`, `.status` | missing |
| providers | `integration.command.connect`, `.cancel` | missing |
| providers | `integration.get` | missing |
| providers (MCP) | `mcp.list` -> `/api/mcp` | present |
| providers (MCP) | `experimental.mcp.connect`, `experimental.mcp.disconnect` | missing |
| servers | server health check (`server.info`) -> `/api/info` | present |
| servers | pairing/QR redeem, registry management | n/a (client-side only, no API route found) |
| workspaces | `location.get` | missing |
| workspaces | `worktree.create` | missing |
| workspaces | `file.list`, `file.read` | missing |
| workspaces | `experimental.file.watch`, `experimental.file.unwatch` | missing |
| workspaces | `session.list` / `event.subscribe` for inventory | present |
| usage | `location.usage` limits sync (`data.location.usage.sync`/`limits`) | missing |

## Screens summary

| Screen | Buildable now? | Missing routes |
| --- | --- | --- |
| security-graph | yes | none |
| customize | yes (config, skill, agent, mcp.list) | none |
| servers | yes | none |
| providers | partly (list, models, credential set/remove) | integration connect/oauth/command/get, experimental.mcp.connect/disconnect |
| security-overview | no | experimental.overview.categories |
| security-issues | no | experimental.issues.get, experimental.issues.setStatus, experimental.rules.compliance |
| workspaces | no (only session list) | location.get, worktree.create, file.list, file.read, experimental.file.watch/unwatch |
| usage | no | location usage limits |

Notes: calls were found by searching each screen directory for `api.*`/`sdk.*`/`client.*` calls. Old-SDK names are mapped to paths by name where an equivalent exists; the old usage route path could not be determined from the app code, so it is listed by its SDK name.
