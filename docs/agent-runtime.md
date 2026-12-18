# Agent runtime

This page describes how the agent runtime (`internal/core/agent` and the packages it uses) behaves, which config keys control it, and what it does not do. Config files and how layers merge are described in [config.md](config.md). Hooks are described in [hooks.md](hooks.md).

## Config keys and defaults

### Keys

| Key | Default | Notes |
|---|---|---|
| `model` | unset | `provider/model`, optionally `#variant`. Used as the default model when it is enabled; see "Default model". |
| `small_model` | unset | Model for session titles. When unset or not available, a small model of the session's provider is used. |
| `runtime.max_retries` | `10` | Retries per step for retryable errors, 0 to 10. Env: `BELLU_MAX_RETRIES`. |
| `runtime.subagent_depth` | `1` | Levels of subagent sessions below a session, 0 to 5. `0` turns subagents off. Env: `BELLU_RUNTIME_SUBAGENT_DEPTH`. |
| `runtime.stream_idle_timeout_s` | `120` | Seconds without a stream part before a model request fails. |
| `compaction.auto` | `true` | Compact when the context window is nearly full. Env: `BELLU_COMPACTION_AUTO`. |
| `compaction.reserve_tokens` | unset | Tokens kept free below the window, as a number (`20000`) or a share (`"10%"`). Unset: 15% of the window, and at least 16,000 tokens on windows of 32,000 or more. A value not smaller than the window is ignored. |
| `compaction.keep_tokens` | `15000` | Tokens of the newest messages kept word for word, 0 to 100,000. |
| `compaction.precompute` | `false` | Write the summary in the background before the window is full. |
| `tool_output.max_lines` | `2000` | Most lines of one tool output sent to the model. |
| `tool_output.max_bytes` | `51200` | Most bytes (50 KiB) of one tool output sent to the model. |
| `websearch` | unset | `false` turns the `websearch` tool off. `{"provider": "exa"}` or `{"provider": "tavily"}` picks the backend. Unset asks the user on first use. |
| `formatters` | unset (off) | `false` or unset: no formatters. `true`: the built-in formatters whose tools are found. An object: the built-ins plus its named entries. |
| `snapshot.enabled` | `true` | Record the work tree of git projects at each step so changes can be shown and undone. |
| `codemode.enabled` | `true` | Offer the `codemode` tool when it has tools to wrap. |
| `codemode.mcp` | `true` | Wrap the tools of MCP servers behind codemode instead of offering them directly. |
| `codemode.tools` | unset | Built-in tool names to wrap as well. By default built-in tools stay direct calls. |
| `plugins.<name>.command` | required | Command and arguments that start a plugin. See [plugins.md](plugins.md). |
| `plugins.<name>.cwd` | project folder | Working directory of the plugin. |
| `plugins.<name>.env` | unset | Variables added to the plugin's environment. |
| `plugins.<name>.enabled` | `true` | `false` keeps the plugin stopped. |
| `plugins.<name>.timeout` | `60` | Seconds allowed for one tool call, 1 to 3600. |
| `plugins.<name>.shell_env` | `false` | Let the plugin use the `shell.before` hook, which can change the folder and environment of every shell command. |
| `providers.<id>.endpoint` | provider default | Base URL of a provider. Required for `azure`. For local servers it replaces the local address. |
| `providers.<id>.env` | provider default | Environment variables that may hold the provider's key. |
| `endpoints.catalog` | unset | URL of the model catalog. Unset: only the bundled catalog is used. Env: `BELLU_CATALOG_URL`. |
| `agents.<name>.steps` | unset (no limit) | Most steps per turn for that agent. No built-in agent has a limit. |

### Permission keys

Permission rules are set under `permissions` and `agents.<name>.permissions`. With no matching rule the action is `ask`.

| Key | Meaning |
|---|---|
| `external_directory` | Paths outside the project ask by default, even when the tool's rule allows. An `allow` rule under this exact key lifts that ask. The `*` rule does not count here. |
| `subagent` | Which agents the `subagent` tool may start. The target is the agent id. |
| `task` | Former name of `subagent`. A rule or agent tool toggle under `task` applies when there is no `subagent` entry. |
| `question` | Allowed for `build` and `plan`, denied for `general` and `explore`. |

### Built-in values

These are not config keys.

| Area | Value |
|---|---|
| Retries | 2 s, doubling, at most 10 s per gap; each gap scaled by a random factor from 0.8 to 1.2 |
| Retries | A provider's Retry-After is honoured up to 15 minutes |
| Retries | "No network path" failures: own budget for 1 hour from the first such failure, gaps up to 30 s |
| Retries | Timed-out attempts: at most 3 retries |
| Continuation | Fail the turn at the 3rd `length` finish in a row |
| Tools | No limit on parallel calls, no path locks; 2 s grace per tool on abort |
| Shell | 2 minute default timeout per command |
| Tool output | Spill files kept 7 days; cleaned at start and every hour |
| Inbox | Default delivery `steer` |
| Compaction | Unknown window: no automatic compaction; a compaction aims at a 200,000 window |
| Compaction | Overflow: one compaction per step, aiming at 85% of the rejected size |
| Precompute | Starts 60,000 tokens below the ceiling (at most half the distance from the cycle start); needs 30 s left of a 5 minute cache life; held summary used only when the newer messages take at most 40% of the budget; stops after 2 failures until the next compaction |
| Snapshots | Untracked files over 2 MiB skipped; pack check at most every 10 minutes, at 2,048 loose objects or 16 packs; never pruned |
| Crash recovery | Claim heartbeat every 10 s; stale after 30 s; at most 10 resumes per turn |
| Titles | At most 100 characters; 20 s timeout; 64 output tokens |
| Websearch | 8 results; 25 s timeout; consent question waits 1 minute; a failed backend rests for its Retry-After or 60 s |
| Question | 1 to 4 items, up to 8 options each, header up to 30 characters |
| Catalog | Refresh every 5 minutes, 10 s timeout per fetch |
| Local providers | Probe every 30 s, 1 s timeout per probe |
| Formatters | 10 s timeout per run |
| Caching | Up to 4 cache marks per request |

## Behaviour

### Default model

The default model is the config `model` when it is enabled in the catalog of usable providers. Otherwise it is the newest enabled text model of all usable providers, by release date. Ties go by provider id, then model id. `GET /api/model/default` returns it.

A session stores a model only when one is named: at creation, by a model switch, or by a prompt that names one. Otherwise the model is resolved again on every turn: the session model, then the agent's model, then the default model. A stored model that is no longer available fails the turn with `model_unavailable`. No model at all fails it with `no_model`. Prompts are never rejected for a missing model.

A provider is usable when it is not disabled and has a key (stored or from its environment variables), or passes its own check: a local server that lists models, the hosted Bellu provider without a key (free models only), or Bedrock with AWS credentials.

### Parallel tools

Each tool call starts as soon as the model stream delivers it, while the model keeps streaming. Tool parts are stored in the order the calls arrived. The step ends when every started call has settled. Stopping the turn cancels running tools.

### Saved approvals

Answering "always" to a permission question saves rules for the project: `*` for most tools, the command prefix plus ` *` for shell (1 to 3 words), and the agent id for `subagent`. A request without save patterns treats "always" as "once". After an "always", other pending questions of the project that the new rules allow are approved.

Rules are stored in the session database and survive a restart. They are listed, edited and removed through `/api/permission/rule`.

A plain reject fails the call as declined, lets the other started calls finish, and ends the turn as aborted. A reject with feedback becomes the call's error result and the model goes on. A reject applies to every pending question of that session.

### Snapshots, undo, redo and diffs

For git projects the runtime records the work tree at the start of each step in a separate repository under `<data>/snapshot/<project>/<worktree hash>`. It reads the user's objects and ignore rules but never writes the user's `.git`. Folders that are not git work trees, or a machine without `git`, get no snapshots. A failed capture is logged and the step goes on.

- `POST /api/session/{id}/revert` hides the messages from a chosen message on and restores the files those messages changed. With `files: false` it only hides the messages.
- `POST /api/session/{id}/unrevert` restores the files from before the revert and lets pending inbox items run.
- A new prompt or a manual compaction commits the revert: the hidden messages are deleted.
- `GET /api/session/{id}/diff` returns the file changes. `session.diff` events report them.

Revert, unrevert and commit answer 409 while a turn runs.

### Inbox, steer and queue, resume

Every prompt goes through the session's inbox, also while a turn runs (the server answers 202). The delivery is `steer` unless the client asks for `queue`.

- Steer items become user messages at the next step boundary of the running turn.
- Queued items start one turn each after a turn completes, steer items first.
- After an aborted or failed turn, pending items wait. New input or `POST /api/session/{id}/resume` starts them.
- Items can be listed, switched between steer and queue, and cancelled under `/api/session/{id}/inbox`. Events: `inbox.added`, `inbox.changed`, `inbox.delivered`, `inbox.removed`.

Delivering input resets the step counter.

### Compaction

The ceiling is the context window minus the reserve (see `compaction.reserve_tokens`). A request above the ceiling is compacted first: older messages are replaced by a summary and the newest `compaction.keep_tokens` tokens stay word for word.

- Overflow: when the provider rejects a request as too long before any output, the runtime compacts once per step and tries again. A summary request that is itself too long is shrunk to 85%, 70%, 50% and then 35% of its first size. This only happens when `compaction.auto` is on.
- Manual: `POST /api/session/{id}/compact` stores a compaction as an inbox item (steer by default). It works when `compaction.auto` is off.
- Precompute: with `compaction.precompute` on, the runtime writes the summary in the background while the prompt cache is still warm, and uses it when the compaction becomes due.

Events: `compaction.started`, `compaction.ended`, `compaction.failed`.

### Continuation and retries

Retryable errors are retried up to `runtime.max_retries` times per step with the backoff in the table above. Each retry publishes `session.retry`. A stream that fails after output started is retried with a hidden "continue" message. A `length` finish adds a hidden message that asks the model to split the work; the third `length` finish in a row fails the turn. An unknown finish reason counts as a retryable failure.

### Step-limit wrap-up

When an agent has `steps` set, the step that reaches the limit is sent with tool choice "none". The tool definitions stay in the request and a wrap-up instruction is added to that request only. Tool calls in that answer get a "tools are disabled" error.

### Crash recovery

A turn writes a claim on its session row when it starts and refreshes it every 10 s. Success, failure and user stop release it. A graceful shutdown keeps it. On start the server resumes each session whose claim is older than 30 s: tool calls left running are failed as interrupted, a hidden "the server restarted, continue" message is added, and the turn goes on. After 10 resumes in one turn the turn fails. A session that another live process runs takes no prompts on this server.

### Subagents

The `subagent` tool runs another agent in a child session and returns its answer.

- `general` has every tool except `question` and `subagent`.
- `explore` has shell, read, list, glob, grep, webfetch and websearch. Paths outside the project are allowed; reading `.env` files asks.
- `seek` finds known CVEs and the commits that fixed them for the weaknesses a task may introduce. It may call only the `seek` tool (no files, shell, questions or subagents) and stops after 4 steps. It writes a plan of likely weaknesses (language, reasoning, and per weakness a CWE id, root cause and code snippet), retrieves matches from the Bellu security knowledge graph, and reports the CVEs and fixes that apply. The `seek` tool and the `seek` subagent are offered only when the knowledge graph is configured (`BELLU_BSKG_*`, see the BSKG docs); otherwise a call to the agent is refused.
- They are subagent-mode agents and are shown in the agent list.
- An agent can name a tool it `Requires`; while that tool is not on offer the agent is not offered as a subagent.
### Session summary
`POST /api/session/{id}/summary` writes two or three sentences on what a session changed, like a pull request description, with the model the session's turns use. It sends the visible conversation text, the tools that ran and the changed files (the end of a long conversation), and stores nothing. The Changes panel has a Summarize button for it.
- Nesting stops at `runtime.subagent_depth` (default 1).
- A call may pass `session_id` of an earlier child to send it a follow-up in the same session.
- The child's model is the call's `model`, else the agent's model, else the parent's model. It is stored on the child.

### Tool output spill

Output over `tool_output.max_lines` or `tool_output.max_bytes` is cut to whole lines. The full text is saved under `<data>/tool-output`, and the cut output says where. The read tool may open these files without asking. If the file cannot be written, the output is cut anyway and the notice says it was not saved.

### Question tool

The `question` tool asks the user 1 to 4 questions with optional choices and blocks until the user answers. Typed answers are always accepted. Pending questions live in memory only. Dismissing a question ends the turn like a plain reject; a dismissal with a message is returned to the model and the turn goes on. Routes: `GET /api/question`, `POST /api/session/{id}/question/{question_id}/reply` and `.../dismiss`. Events: `question.asked`, `question.replied`.

### Websearch

The `websearch` tool is always offered unless `websearch` is `false`. When no choice is stored, the first call asks the user to allow search over all backends, pick one backend, or turn search off. The answer is stored in the app settings. Backends:

- `exa` works without a key; an optional key comes from the stored `exa` credential or `EXA_API_KEY`.
- `tavily` needs a key: the stored `tavily` credential or `TAVILY_API_KEY`.

When search rotates over both, a failed backend rests and the other one is used.

### Prompt caching and cost

Caching is on. Requests carry up to 4 cache marks: the last tool definition, the first and last system block, and the last message. Providers with automatic caching get no marks but a cache key: the session id, the parent's id for a child, or the source's id for a fork.

Stored usage includes cache read and cache write tokens. The cost of a response is

```
((input − cache_read − cache_write) × input price
 + cache_read × cache read price
 + cache_write × cache write price
 + output × output price) / 1,000,000
```

with catalog prices per million tokens. A missing cache price is charged at the input price.

### Stable prefix, environment, date and instructions

The start of every request stays the same within a session so the cache can be reused. It holds the system prompt, an environment entry (working folder, workspace root, whether it is a git repository, platform, temp folder) and the instructions as first read (AGENTS.md and `instructions`).

The date is a separate entry with day precision. Instructions are read again before every step. When they change, the change is stored once in the history as a hidden message with the new content, and the prefix stays as it was.

### Fine-grained events

Besides `message.updated` and `message.part.updated` (coalesced to one per 50 ms), the event stream carries:

- `turn.started`, `step.started`, `step.ended`
- `text.delta`, `reasoning.delta`
- `tool.input.started`, `tool.input.delta`, `tool.input.ended`

The delta events are not kept in the replay buffer. A client that reconnects gets the full parts from `message.part.updated`.

### Providers

- Local servers: `ollama` (`http://127.0.0.1:11434/v1`), `lmstudio` (`http://127.0.0.1:1234/v1`) and `vllm` (`http://127.0.0.1:8000/v1`). They need no key and are usable while they list at least one model. Each is probed every 30 s with a 1 s timeout; a failed probe keeps the last list. `providers.<id>.endpoint` changes the address. With `BELLU_REMOTE_WORKSPACE=true` no probe runs, because the local address would name the remote machine.
- `xai`: OpenAI-compatible API at `https://api.x.ai/v1`, key from `XAI_API_KEY`.
- `azure`: Azure OpenAI v1 API of one resource. Set `providers.azure.endpoint` to `https://<resource>.openai.azure.com/openai/v1`; key from `AZURE_API_KEY`.
- Catalog: the bundled catalog is used at boot. With `endpoints.catalog` set, it is refreshed every 5 minutes with a 10 s timeout.

Google Vertex is not available yet.

### Session titles

An untitled top-level session gets a title when its first prompt is delivered. The model is `small_model`, else a small model of the session's provider, else the session's model. If the small model fails, the session's model is tried once. The title is the first non-empty line of the answer, at most 100 characters. A title the user set is never replaced.

### Formatters

With `formatters` on, files that the write, edit and patch tools change are formatted. `true` turns on 26 built-in formatters (gofmt, prettier, biome, ruff, rustfmt and others); each is active only when its tool, and for some a project file, is found. An object adds or overrides named entries:

```json
{
  "formatters": {
    "prettier": { "disabled": true },
    "mdfmt": { "command": ["mdfmt", "-w", "$FILE"], "extensions": [".md"], "environment": { "MDFMT_WIDTH": "100" } }
  }
}
```

Commands run without a shell in the project folder. `$FILE` is the absolute path of the changed file. The matching formatters are tried in list order until one exits 0. Each run has 10 s; on timeout its process group is killed. Failures are logged and the tool result does not change.

### Codemode

The `codemode` tool runs a short JavaScript program that calls tools and sends back only its result, so the model can chain, loop over or filter many calls in one step. Programs call tools as `await tools.<name>(input)`; a tool returns its text, or the parsed value when the text is a JSON object or array, and a failed call throws. The program's `return` value, or its last expression, comes back as JSON, along with `console` output.

- Each run gets a fresh JavaScript engine (goja) with no `require`, imports, timers, `fetch`, filesystem or process access. Only `tools` reaches the outside.
- Every tool call goes through the normal tool path: it is checked under that tool's own permission key, fires `tool.before` and `tool.after`, runs formatters and is cut to the output limits. The `codemode` call itself is checked under `codemode`.
- Limits per run: 30 s, 50 tool calls, 256 KiB of tool output and console text. A limit stops the program even when it catches the error. Errors name the line and column.
- Tool calls in a program run one after another.
- Which tools are wrapped: MCP tools by default (`codemode.mcp`), plus built-in tools listed in `codemode.tools`. Wrapped tools are not offered to the model directly. Without any wrapped tool the `codemode` tool is not offered.

### Worktrees

A session can work in a git worktree: a separate folder on its own branch. Its file tools, shell commands, formatters, snapshots (undo and the Changes panel) and environment entry then use that folder, and the user's checked-out folder is not touched.

- Worktrees live under `<data>/worktree/<project id>/<branch>`. A new branch starts at the commit the project folder has checked out; a branch checked out anywhere else is refused.
- Routes: `GET /api/worktree`, `POST /api/worktree` (`branch`, optional `session_id` to switch that session), `POST /api/worktree/remove` (`directory`, `force`), `POST /api/worktree/finish` (`directory`, `merge`), `PATCH /api/session/{id}/directory`.
- Remove refuses a worktree with uncommitted changes unless `force` is set; the branch is kept. Finish with `merge` merges the branch into the branch of the project folder, which must be clean, then removes the worktree; finish without `merge` discards the changes and deletes the branch. Sessions in a removed worktree go back to the project folder.
- The `worktree` tool lets the agent `create` one and move into it, `switch` folders, or `remove` its worktree. Its permission target is the action.
- Git runs as a separate program with explicit arguments, never through a shell.
- The web app shows the worktree's branch above the composer with Back to project, Merge and Discard, or a New worktree button.
- Limit: revert and the Changes panel use the snapshots of the folder the session works in now. Changes made in another folder are not shown after a switch.

### Background subagents

A `subagent` call with `background: true` returns at once with the child's `session_id`; the parent keeps working. When the child's turn ends, its result is put in the parent's inbox as a synthetic message with the default delivery (steer): a running turn takes it at its next step, an idle parent starts a turn for it.

- The depth limit applies as for a normal call.
- Stopping the parent (`POST /api/session/{id}/interrupt`) or deleting it stops its background children; their results are then not delivered.
- `GET /api/session/{id}/background` lists the running children. Events: `subagent.background.started` and `subagent.background.ended` (with the outcome).
- The owed result is stored in the session database (migration 0013) until it is delivered. After a restart or a crash, the next start first resumes the parents' turns, then resumes each child's interrupted turn and delivers its result when it ends. A child that had already finished, or whose turn was resumed too often, has its result delivered at once. Each result is delivered at most once, and a child stopped with its parent delivers nothing.
- The web app shows a pill with the running children, each linking to its session.

### Schedules
A schedule sends a session a prompt later: once after a delay (`in`), once at a time (`at`), every interval (`every`, at least 30 s) or on a five-field cron expression (`cron`, with `@daily`-style shorthands). `at` and `cron` use `tz` (an IANA zone) or the server's zone. Repeating schedules may stop with `ends`: `after` a duration, `at` a time, or after a number of `times`, whichever comes first.
- When a schedule fires, its prompt goes into the session's inbox as a queued prompt: an idle session starts a turn, a busy one runs it after the current turn. The message is a normal user message.
- Schedules are stored in the session database (migration 0011) and survive restarts. Slots missed while the server was down are not replayed: a due schedule fires once, marked `late`, and continues at its next slot. A one-shot whose prompt could not be sent is tried again a minute later.
- Conditions run before a schedule fires, with no model call. `if` is checked on each slot and fires every time it passes; `until` polls and fires once when it passes, then the schedule is done (by default every 30 seconds for 24 hours; an until schedule that never passes ends as `expired`). Only one of the two per schedule.
  - A shell condition (`run`) runs in the session's folder for at most 1 minute. Alone, exit 0 passes and any other exit is "not yet". With `is` (trimmed output equals), `matches` (regular expression) or `changes` (output differs from the last check), a non-zero exit is a check error. Its output is added to the prompt when it passes.
  - A code condition (`code`) is a codemode program (30 s, 20 tool calls, 32 KiB of output) with the globals `state` (what the last check returned, `null` at first), `now` (unix ms) and `runs` (earlier checks). It returns `true`, `false` or `{wake, state, message}`; `message` is added to the prompt. It must call tools by name (`tools.read(...)`, `tools["x"](...)`).
  - Unattended runs: when the agent makes a schedule with a condition, the user is asked once, through the normal permission flow, for the shell command or for each tool the program names. A schedule the user makes through the API or the panel is approved by them. When a check runs later, deny rules still apply, nothing waits for a reply, and a tool call the rules would ask about runs only when its tool was approved with the schedule.
  - The first check runs when the schedule is made: it sets the starting state (so `changes` and code checks compare against it), refuses a broken check at once, and fires an `until` schedule that already passes at its first slot. A failed check is recorded (`failed`, with the error) and the schedule goes on at its next slot. Outcomes: `fired`, `late`, `checked` (did not pass), `expired`, `failed`.
- Pausing stops a schedule; resuming continues at its next slot, and a one-shot that fell due while paused fires at once. Deleting a session deletes its schedules. A session may have at most 50 schedules that are not done.
- Schedules are stored in migrations 0011 and 0014 (conditions, check state, approved tools).
- Routes: `POST /api/schedule`, `GET /api/schedule?session_id=`, `GET /api/schedule/{id}`, `POST /api/schedule/{id}/pause`, `POST /api/schedule/{id}/resume`, `DELETE /api/schedule/{id}`. Events: `schedule.updated`, `schedule.deleted`.
- The `schedule` tool lets the agent `create`, `list`, `pause`, `resume` and `delete` schedules of its own session. Its permission target is the action.
- The web app has a Schedules panel in the right dock with the next run of each schedule, pause, resume, delete and a form to add one.
### Artifacts
An artifact is a set of files the agent makes for the user to look at, outside the project: an HTML page with its CSS, JS and images, an SVG or PNG chart, a Markdown report.
- The `artifact` tool can `create` (title, files, optional entry; the entry defaults to `index.html`, then the first file), `update` (files to write, `remove`, new title or entry), `list` and `read`. Its permission target is the action. Each change is a new version.
- Files come as text (`files`), base64 (`binary`), or copied from the project (`copy`: artifact path to a path in the session's folder, for example an image a script rendered). A copy is checked under the `read` tool's permission rules (and may ask), and files outside the project are refused.
- Limits: 64 files, 1 MiB per file, 8 MiB per artifact. Paths are relative, use `/`, and may not contain `.` or `..` segments. A file that is not UTF-8 text is marked `binary`; the file and preview routes return it base64-encoded with `encoding: "base64"`, and the `read` action of the tool does not show its bytes to the model.
- Files live under `<data>/artifact/<project id>/<artifact id>/v<version>`; the rows are in the session database (migration 0012). Deleting a session deletes its artifacts; their folders are removed at the next start.
- Routes: `GET /api/artifact?session_id=`, `GET /api/artifact/{id}`, `GET /api/artifact/{id}/file?path=`, `GET /api/artifact/{id}/preview`, `DELETE /api/artifact/{id}`. Events: `artifact.updated`, `artifact.deleted`.
- The preview route returns the entry. For an HTML entry, every relative `src`, `href` and CSS `url()` that names another file of the artifact is replaced by a `data:` URL. The web app shows HTML and SVG in an `<iframe sandbox="allow-scripts">` from `srcdoc`: scripts run, but the frame has an opaque origin, so it cannot read the app, its cookies or the API. An image entry (PNG, JPEG, GIF, WebP) is shown as an image, Markdown is rendered, other text files are shown as text, and other binary entries are named but not shown.
### Plugins
Plugins are local programs listed under `plugins` in the config. The server starts each one and speaks JSON-RPC 2.0 with it over stdin and stdout, one message per line. A plugin can add tools; add or change agents, providers, models, MCP servers, skills, commands and web search through a config layer; serve model providers of its own; take part in the `prompt`, `tool.before`, `tool.after`, `permission.evaluate`, `session.idle`, `retry`, `shell.before` and `context` hook points; and ask the user to approve its own actions.
- Config layers: a plugin's layer is merged above the defaults and below every config file and variable, so the user's config always wins; it goes away when the plugin stops, and `config/update` replaces it. A plugin may not set permissions (also not per agent), paths, plugins, the server or the Bellu endpoints, and on providers it does not serve only names and models.
- Model providers: a plugin lists providers and their models at start; their requests go to the plugin as `model/stream` and the reply comes back as streamed `model/part` messages. Its models show in the model list while the plugin runs.
- The `context` hook runs before each model request: handlers may change the system blocks and tool descriptions, or remove tools from that request (a removed tool cannot run in that step). Changing the request from step to step lowers prompt-cache reuse. The protocol is in [plugins.md](plugins.md).
- Plugin tools are named `<plugin>_<tool>`. They go through the normal tool path (permission check under their own name, hooks, output limits) and are wrapped by codemode like MCP tools (`codemode.mcp`). A plugin tool whose name an MCP tool already has is not offered.
- A config change restarts only the plugins whose entry changed. A plugin that exits is restarted after 1 s, 2 s, 4 s and so on (at most 60 s); after 5 restarts in a row it stays failed until its config changes. A plugin that ran 5 minutes gets its restarts back.
- `GET /api/plugin` lists the plugins with their status, tools, hook points, restart count and last error (with the end of its stderr). Event: `plugin.status`. The web app shows them under Settings, Plugins.
- Plugin permissions: a plugin sends `permission/ask` with a session, an action and a target. The server decides it like a tool call under the key `<plugin>_<action>` (so `permissions` rules and saved "allow always" answers apply), asking the user in that session when the rules say ask, and answers `allow`, `reject` (with the user's feedback) or `deny`.
- `shell.before` can change the folder and environment of every shell command, so a plugin may use it only when its config sets `shell_env: true`; otherwise its start fails with a message naming the key.
- Plugins run with the user's rights, like local MCP servers. Only list programs you trust.
### Hooks
The runtime calls compiled-in Go handlers at `prompt`, `tool.before`, `tool.after`, `permission.evaluate`, `retry`, `session.idle`, `shell.before` and `context`. Plugins take part in all of them (see "Plugins"). Only `tool.before` can reject a call. See [hooks.md](hooks.md).

## Out of scope

| Tool or feature | Reason |
|---|---|
| Image generation | Needs image-model providers and image output. No provider here offers it. |
| Session rename and move tools | Users rename sessions in the app (`PATCH /api/session/{id}`) and titles are generated. Moving sessions between projects has no route. |
| Go plugin modules (`.so`) and WASM plugins | Plugins are separate programs over JSON-RPC instead, so they can be written in any language and a crash does not take the server down. |
| Other hook points (context, compaction, title, model and HTTP requests) | Not needed by any current feature. |
| Websearch backends other than `exa` and `tavily` | These two cover keyless and keyed search. More backends can use the same interface. |

## Future work

- **LSP diagnostics.** Neither this runtime nor the old one reports language server diagnostics to the model. It is listed here so it is not taken for a missing feature of this work.
- **Google Vertex provider.** Skipped for now.
