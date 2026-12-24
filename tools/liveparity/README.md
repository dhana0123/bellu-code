# Live parity harness

Spec: `.kiro/specs/opencode-parity-gaps` (Requirement 17, design "Live parity harness").

## Oracle (OpenCode reference side)

`oracle/run.ts` runs OpenCode from source in `/home/ubuntu/opencode-ref` and prints one
JSON line: `{"events":[...],"text":"...","exitCode":n,"stderr":"..."}`. `oracle.go`
(`Oracle.Run`) starts it with `bun`, cwd set to the OpenCode checkout, and a fresh temp
home that is removed afterwards.

What the script does:

1. Creates `<home>/{config,data,state,cache}` and writes `<home>/opencode.json`:
   ```json
   { "update": "disable",
     "providers": { "<provider>": { "settings": { "baseURL": "<proxy URL>", "apiKey": "{env:<KEY_ENV>}" } } } }
   ```
   The key is an `{env:NAME}` reference that OpenCode resolves at load time, so the key value
   is never written to disk or put on a command line.
2. Runs, with cwd = workdir (OpenCode uses `process.cwd()` as the session directory):
   ```
   bun /home/ubuntu/opencode-ref/packages/cli/src/index.ts run \
     --standalone --format json --thinking --auto --model <provider>/<model> "<prompt>"
   ```
   with env `HOME`, `OPENCODE_TEST_HOME` = temp home, `XDG_{CONFIG,DATA,STATE,CACHE}_HOME`
   under it, `OPENCODE_CONFIG=<home>/opencode.json`, `OPENCODE_CONFIG_PROJECT_DISABLE=1`, and
   `BUN_OPTIONS=--preload=<@opentui/solid/preload resolved from packages/cli>`.
3. Collects the stdout JSON events, joins `text` events into `text`, and redacts every env
   value whose name contains KEY/TOKEN/SECRET/PASSWORD (and the `--key-env` value) from the
   output. The Go wrapper scrubs the key again from stderr and errors.

CLI facts (from `packages/cli/src/commands/commands.ts`, `commands/handlers/run.ts`,
`run/run.ts`, `run/noninteractive.ts`, `server-process.ts`):

- `run` takes the message as positional args. `--format json` prints one event per line
  (`step_start`, `text`, `reasoning`, `tool_use`, `step_finish`, `error`, ...).
  `--thinking` is needed for `reasoning` events. `--auto` auto-approves permissions.
  `--standalone` (global flag) starts a private server child (`bun src/index.ts serve`).
- The private server is spawned in the cwd. Bun reads `bunfig.toml`, which holds the
  `@opentui/solid/preload` needed for the `.tsx` sources, only from the cwd. Outside the
  checkout the server fails with `Cannot find module 'react/jsx-dev-runtime'`. Passing the
  preload in `BUN_OPTIONS` fixes this, and the child inherits it.
- Models come from the models.dev catalog (`https://models.opencode.ai`, network). A model
  that is not in the catalog fails with `provider.no-route` "Model unavailable", e.g.
  `openai/gpt-5`. List the valid ids with `opencode models --standalone` using the same env.
  `OPENCODE_MODELS_PATH` / `OPENCODE_DISABLE_MODELS_FETCH` exist for offline catalogs.
- A provider error is reported as an `error` event while the CLI still exits 0.

### Dry run against a local fake server

This confirms that requests go to the overridden base URL without calling a real provider
(the models catalog fetch still needs network):

```
cd /home/ubuntu/bellu-code-next
LIVEPARITY_ORACLE_E2E=1 go test ./tools/liveparity/ -run TestOracleAgainstFakeServer -count=1 -v
```

Recorded result (2026-12-23): requests `POST /v1/responses`, `GET /v1/responses`,
`POST /v1/responses`, `POST /v1/responses` reached the fake server with the env key as the
bearer token, and the oracle returned 2 events (`step_start`, then `error` with
`provider.auth` 401 from the fake).

The same script can be run by hand:

```
cd /home/ubuntu/opencode-ref
FAKE_KEY=sk-fake-1234567890 bun /home/ubuntu/bellu-code-next/tools/liveparity/oracle/run.ts \
  --home /tmp/lp/home --workdir /tmp/lp/wd --provider openai --model gpt-5.4 \
  --base-url http://127.0.0.1:18999/v1 --key-env FAKE_KEY --prompt hi
```

Unit tests for the wrapper use a fake `bun` shell script: `go test ./tools/liveparity/ -run Oracle`.
