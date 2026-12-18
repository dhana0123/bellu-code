# Hooks

Hooks are Go functions that the agent runtime calls at fixed points. They let built-in features change a prompt, a tool call, a permission decision, a retry, a shell command or what happens when a session goes idle, without changing the step loop.

Hooks are compiled-in Go handlers; the code lives in `internal/core/hook`. Plugins from the config take part in five hook points through handlers the plugin package registers; see [plugins.md](plugins.md).

## Registering a handler

Handlers are added in `registerHooks` in `cmd/bellu/serve.go`. The runtime ships no handlers yet.

```go
func registerHooks(hooks *hook.Runner) {
	// Block shell commands that remove the whole home folder.
	hooks.Register(hook.ToolBefore, func(ctx context.Context, ev *hook.Event) error {
		if ev.Tool != "shell" {
			return nil
		}
		var in struct{ Command string `json:"command"` }
		if err := json.Unmarshal(ev.Input, &in); err != nil {
			return nil
		}
		if strings.Contains(in.Command, "rm -rf ~") {
			return errors.New("this command is blocked by a hook")
		}
		return nil
	})
}
```

`Register` returns a function that removes the handler again. Handlers of one point run in the order they were registered.

## Handler contract

A handler has the type `func(ctx context.Context, ev *hook.Event) error`.

- `ev` is passed by pointer. A handler changes the run by editing the fields its point allows. Fields a point does not use are zero.
- `ev.Point` and `ev.SessionID` are always set. `ev.Agent` is the selected agent's name when it is known.
- The next handler of the same point sees the edits of the earlier ones.
- A panic is recovered and treated as an error.
- Only `tool.before` may fail. Its first error stops the remaining `tool.before` handlers and rejects the call. At every other point an error or panic is logged, the next handler runs, and the runtime goes on.
- Handlers run on the runtime's own goroutines and block it while they run. Keep them short.

## Hook points

| Point | When it runs | What a handler may change | Error |
|---|---|---|---|
| `prompt` | In `Runner.Submit`, before a prompt is stored in the inbox | `ev.Prompt.Text`; `ev.Prompt.Delivery` (`steer` or `queue`; any other value is ignored) | logged |
| `tool.before` | Before a tool call is validated, checked against permissions and run | `ev.Input`, the call's JSON arguments. The new input is validated again. | rejects the call |
| `tool.after` | After a tool call succeeded and formatters ran, before the output is cut to the size limits | `*ev.Output`, the result text; `ev.Metadata` | logged |
| `permission.evaluate` | After the permission rules and saved approvals decided a call, before the user is asked | `*ev.Effect`: `allow`, `ask` or `deny`. An unknown value is logged and the rules' effect stays. | logged |
| `retry` | Before the runtime waits to retry a failed model request | `ev.Retry.Delay` (a negative value counts as 0); `ev.Retry.Cancel` | logged |
| `session.idle` | When a turn ended and the session is about to go idle | `ev.Idle.Add`, prompts to store in the inbox | logged |
| `shell.before` | Before the shell tool starts a command | `ev.Shell.Dir` (must exist); `ev.Shell.Env`, the variables added to the server environment | logged |
| `context` | Before each model request | `ev.Context.System` (system blocks); each `ev.Context.Tools[i].Description`, or `.Remove` to take a tool off that request | logged |

### `prompt`

Fires for every prompt, including prompts sent while a turn runs. The delivery is already resolved (steer when the client gave none).

### `tool.before`

`ev.Tool`, `ev.CallID` and `ev.Input` are set. When a handler returns an error, the tool does not run and the error text becomes the call's error result. The model sees it and the turn goes on. This point fires for every call, also for calls that the permission rules would deny.

### `tool.after`

`ev.Tool`, `ev.CallID`, `ev.Input`, `ev.Output` and `ev.Metadata` are set. It does not fire when the tool failed. The edited text is then cut to `tool_output.max_lines` and `tool_output.max_bytes` like any other output.

### `permission.evaluate`

`ev.Tool` is the permission key (for example `subagent`), `ev.Target` is the path, command, URL or name the check decides, and `ev.Effect` holds the rules' effect. A handler that sets `allow` skips the question to the user; `deny` denies the call; `ask` asks even when a rule allows.

Limit: `ev.Agent` is empty here. The permission manager does not know the agent name. Use `ev.SessionID` if you need to tell sessions apart.

### `retry`

`ev.Retry.Attempt` counts the failed attempts of the step so far, from 1. `ev.Retry.Err` is the error of the failed attempt and `ev.Retry.Delay` the planned wait. The hook fires before `session.retry` is published, so the event carries the edited delay.

Setting `Cancel` stops retrying and the step fails with `Err`. Limit: a cancelled retry stores no error on the failed assistant message. Clients learn about it through the `session.error` event.

### `session.idle`

`ev.Idle.Outcome` is how the turn ended: `completed`, `aborted` or `failed`. Each entry of `ev.Idle.Add` is stored as a pending inbox prompt. Empty texts are skipped and a delivery other than `queue` becomes `steer`. After a completed turn the first added prompt starts the next turn. After an aborted or failed turn the prompts wait like any parked item, until new input or `POST /api/session/{id}/resume`.

The hook does not fire while the server shuts down.

Limit: handlers run while the session's runner lock is held. They must not call `Runner` methods (`Submit`, `Abort`, `Resume` and so on), or the session deadlocks. Put work that needs the runner on its own goroutine.

### `shell.before`

`ev.Tool` is `shell`, `ev.CallID` is the call id. `ev.Shell.Command` is the command line; changing it has no effect. `ev.Shell.Env` starts with `AGENT=1`, `BELLU=1` and `BELLU_SESSION_ID=<id>`. Handlers may set, change or delete entries. Deleting an entry only stops it from being added; a variable that is already in the server environment stays.
