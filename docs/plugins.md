# Plugins

A plugin is a local program that adds tools, agents, model providers, models and MCP servers, and takes part in hook points. You list it in the config:

```jsonc
{
  "plugins": {
    "lint": {
      "command": ["python3", "/home/me/bellu-plugins/lint.py"],
      "env": { "LINT_LEVEL": "strict" },
      "timeout": 120
    },
    "venv": {
      "command": ["/home/me/bellu-plugins/venv-env"],
      "shell_env": true
    }
  }
}
```

The server starts the command in the project folder (or `cwd`) with the server's environment plus `env`. It talks to the plugin with JSON-RPC 2.0 over stdin and stdout: one JSON object per line, in UTF-8, each at most 8 MiB. Lines on stdout that are not JSON-RPC are ignored. Write logs to stderr or send `log` notifications; the end of stderr shows in the plugin's status when it fails.

## Messages

The server sends requests and the plugin answers each one with the same `id`. A plugin may answer requests in any order, and may send requests of its own (`permission/ask`).

### `initialize`

Sent once after start. Answer within 10 seconds.

```json
{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocol":1,"name":"lint","project_dir":"/home/me/app","version":"1.4.0"}}
```

The answer lists the plugin's tools, the hook points it wants, and optionally a config layer and model providers (see below):

```json
{"jsonrpc":"2.0","id":1,"result":{
  "tools":[{"name":"run","description":"Run the linter on a path","input_schema":{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}}],
  "hooks":["tool.after"]
}}
```

A plugin can also list `"skills": ["skills"]`: skill folders (each holding `<name>/SKILL.md`) relative to the plugin's working folder. They appear in `skill.list` with source `plugin` and in the `skill` tool while the plugin runs, and go away when it stops or its config entry is removed. Skill folders that resolve outside the working folder (absolute paths, `..`, symbolic links) are skipped with a warning naming the plugin. Project and configured skills override plugin skills of the same name.

The model sees the tool as `lint_run` (`<plugin>_<tool>`, with characters other than letters, digits, `_` and `-` replaced by `_`). An unknown hook point or a repeated tool name fails the start.

### Config layer: agents, providers, models, MCP servers, skills

`config` in the `initialize` answer is a partial Bellu config. While the plugin runs it is merged above the built-in defaults and **below** every config file and `BELLU_*` variable, so the user's own config always wins. Layers of several plugins merge in plugin-name order. When the plugin stops or fails, its layer goes away. Sending the notification `config/update` with `{"config": {…}}` replaces the layer at any time (for example after the plugin fetched team settings); the server reloads the config at once.

```json
"config": {
  "agents": {"reviewer": {"mode": "subagent", "description": "Reviews diffs against the team style guide", "prompt": "…"}},
  "providers": {"anthropic": {"models": {"claude-old": {"disabled": true}}}},
  "mcp": {"tickets": {"type": "remote", "url": "https://mcp.example.com"}},
  "default_agent": "build"
}
```

Allowed top-level keys: `agents`, `providers`, `mcp`, `skills`, `commands`, `websearch`, `model`, `small_model`, `default_agent`. A plugin may not set `permissions` (also not inside an agent), `paths`, `plugins`, `server`, `endpoints` or the other keys, so it cannot widen what the agent may do. On a provider it does not serve itself, a plugin may only set `name` and `models` (add, rename or disable models, change limits); the endpoint, headers, key variables and options of other providers stay the user's, so a plugin cannot send their requests or keys elsewhere. A layer that breaks these rules fails the start; a bad `config/update` is logged and the old layer stays.

### Model providers: `model/stream`

A plugin can serve model providers. List them in the `initialize` answer:

```json
"providers": [{"id": "team-llm", "name": "Team gateway", "models": [{"id": "fast", "name": "Fast", "context": 128000, "output": 8000}]}]
```

The models appear in the model list as `team-llm/fast` and can be picked like any model (set `model` in the layer to make one the default). An id must be lower-case letters, digits, `-` and `_`, and may not be a built-in provider or one another plugin serves. The provider is usable only while the plugin runs. For each model request the server sends `model/stream`:

```json
{"jsonrpc":"2.0","id":7,"method":"model/stream","params":{"request_id":"req_…","provider":"team-llm","model":"fast",
  "system":["…"],"messages":[{"role":"user","text":"hi"},{"role":"assistant","text":"","tool_calls":[{"id":"t1","name":"read","arguments":{"path":"a"}}]},{"role":"tool_result","tool_call_id":"t1","text":"…"}],
  "tools":[{"name":"read","description":"…","input_schema":{…}}],"tool_choice":"","max_output":8000}}
```

The plugin streams the reply as `model/part` notifications with the same `request_id`, then answers the request with `{}`:

```json
{"jsonrpc":"2.0","method":"model/part","params":{"request_id":"req_…","type":"text","text":"Hello"}}
{"jsonrpc":"2.0","method":"model/part","params":{"request_id":"req_…","type":"tool_call","id":"t2","name":"grep","arguments":{"pattern":"TODO"}}}
{"jsonrpc":"2.0","method":"model/part","params":{"request_id":"req_…","type":"finish","reason":"tool_calls","input_tokens":1200,"output_tokens":40}}
{"jsonrpc":"2.0","id":7,"result":{}}
```

Part types: `text`, `reasoning`, `tool_call`, `usage` and `finish` (`stop`, `tool_calls` or `length`). Without a `finish` part the reply ends with `stop`, or `tool_calls` when it called tools. An error answer fails the request; its `data` may carry `{"kind": "rate_limit"}` or another provider error kind (`timeout`, `server`, `auth`, `invalid_request`, `context_overflow`, …), and retryable kinds are retried like any provider's. When the turn is stopped the server sends `$/cancel`.

### `tool/call`

Runs one tool. Answer within `timeout` seconds (default 60); a late answer is reported to the model as an error.

```json
{"jsonrpc":"2.0","id":2,"method":"tool/call","params":{"tool":"run","input":{"path":"src"},"session_id":"ses_…","call_id":"call_…"}}
{"jsonrpc":"2.0","id":2,"result":{"text":"2 problems in src/a.go","is_error":false,"metadata":{"problems":2}}}
```

`text` is what the model reads. `is_error` marks a failed call. `metadata` is stored with the tool part. The call has already passed the permission check under the tool's name (`lint_run`), so `permissions` rules apply as for any tool.

### `hook/fire`

Sent for each hook point the plugin asked for. Answer within 5 seconds. Every result field is optional; leave out what you do not change.

| Point | Fields sent | Result fields |
|---|---|---|
| `prompt` | `session_id`, `agent`, `text`, `delivery` | `text` replaces the prompt; `delivery` (`steer` or `queue`) changes how it is delivered |
| `tool.before` | `session_id`, `agent`, `tool`, `call_id`, `input` | `error` rejects the call with that text; `input` replaces the arguments (they are checked again) |
| `tool.after` | `session_id`, `agent`, `tool`, `call_id`, `input`, `output` | `output` replaces the result text |
| `permission.evaluate` | `session_id`, `tool`, `target`, `effect` | `effect` (`allow`, `ask` or `deny`) replaces the decision |
| `session.idle` | `session_id`, `outcome` | `add`: prompts (`text`, optional `delivery`) to store before the session goes idle |
| `retry` | `session_id`, `attempt`, `error`, `delay_ms` | `cancel: true` stops retrying; `delay_ms` replaces the wait |
| `context` | `session_id`, `agent`, `model`, `system`, `tools` (`name`, `description`) | `system` replaces the system blocks; `system_append` adds blocks at the end; `tools` maps a tool name to `{"description": "…"}` or `{"remove": true}`. A removed tool is not offered in that request and a call to it does not run |
| `shell.before` | `session_id`, `tool`, `call_id`, `command`, `dir`, `env` | `dir` replaces the working folder (it must exist); `env` sets variables, and a `null` value removes one. Needs `shell_env: true` in the plugin's config |

At `tool.before`, an error result or a timeout rejects the call; a plugin that is not running (starting, restarting or failed) is skipped. At the other points errors are logged and the runtime goes on unchanged. When several plugins use the same point they run in name order, each seeing the changes of the ones before.

### `composer/status`
A plugin that sets `"composer_status": true` in its `initialize` answer is asked for small status items to show in the Composer footer. The server sends the session id and the session folder:
```json
{"jsonrpc":"2.0","id":9,"method":"composer/status","params":{"session_id":"ses_…","dir":"/home/me/app"}}
{"jsonrpc":"2.0","id":9,"result":{"items":[{"id":"lint","text":"3 warnings","severity":"warning"}]}}
```
`severity` is `info`, `warning` or `error` (anything else counts as `info`). Answer within 1 second: a plugin that is late or answers an error is left out of that reply and the failure is logged. The server keeps at most 3 items per plugin and cuts each `text` to 40 characters. Clients read the items with `GET /api/session/{id}/composer-status`.

### `permission/ask` (plugin to server)

A plugin may ask the user to approve one of its own actions, for example before it deploys or deletes something. It sends a request with its own `id` and waits for the answer:

```json
{"jsonrpc":"2.0","id":"a1","method":"permission/ask","params":{"session_id":"ses_…","action":"deploy","target":"production","save":["production"]}}
{"jsonrpc":"2.0","id":"a1","result":{"decision":"reject","feedback":"not before the release"}}
```

The server decides it like a tool call under the key `<plugin>_<action>` (here `ops_deploy`): `permissions` rules for that key apply, a saved "allow always" answer applies, and otherwise the user is asked in the session. `save` holds the patterns an "allow always" answer stores (default `*`). `decision` is `allow`, `reject` (the user said no; `feedback` holds what they wrote) or `deny` (a rule forbids it). The request may wait as long as the user takes; the plugin keeps answering other requests meanwhile.

### Notifications

- Plugin to server: `config/update` with `{"config": {…}}` replaces the plugin's config layer; `model/part` carries the reply of a `model/stream` request.
- Server to plugin: `shutdown` before the server stops the plugin. The server then closes stdin and kills the plugin's process group after 2 seconds. `$/cancel` with `{"id": …}` when the server stopped waiting for a request.
- Plugin to server: `log` with `{"level": "info", "message": "…"}`. The line goes to the server log.

## Lifecycle

- Status: `starting`, `running`, `failed` or `disabled` (`enabled: false`). `GET /api/plugin` and Settings, Plugins show it with the tools, hook points, restarts and last error.
- A plugin that exits is restarted after 1 s, 2 s, 4 s and so on, at most 60 s. After 5 restarts in a row it stays `failed` until its config entry changes. A plugin that ran for 5 minutes gets its restarts back.
- Editing the config restarts only plugins whose entry changed.

## Example

A plugin in Python that adds one tool:

```python
import json, sys

def send(msg):
    sys.stdout.write(json.dumps(msg) + "\n")
    sys.stdout.flush()

for line in sys.stdin:
    req = json.loads(line)
    method, rid = req.get("method"), req.get("id")
    if method == "shutdown":
        break
    if method == "initialize":
        send({"jsonrpc": "2.0", "id": rid, "result": {
            "tools": [{"name": "word_count", "description": "Count the words of a text",
                       "input_schema": {"type": "object", "properties": {"text": {"type": "string"}}, "required": ["text"]}}],
            "hooks": []}})
    elif method == "tool/call":
        words = len(req["params"]["input"].get("text", "").split())
        send({"jsonrpc": "2.0", "id": rid, "result": {"text": f"{words} words"}})
    elif rid is not None:
        send({"jsonrpc": "2.0", "id": rid, "error": {"code": -32601, "message": "unknown method"}})
```

## Trust

A plugin runs with your rights, like a local MCP server, and sees what its hook points send it (prompts, tool arguments and results, and the whole conversation when it serves a model). Only list programs you trust.

Unlike plugins that run inside the server, a plugin here cannot swap the code that talks to a built-in provider; serving its own provider through `model/stream` covers that need, and a crashing plugin never takes the server down.
