# Design Document: Bellu Code TUI

## Overview

`bellu tui` is a full-screen terminal client for the Bellu Code Core. It talks to the Core only through the HTTP API under `/api` and the SSE stream at `/api/event`. It adds no second agent runtime. It matches the Web_App in theme, timeline rows, tool renderers, navigation destinations and shortcuts, and matches the Reference_TUI in interaction model (command palette, dialogs, leader key, inline permission and question prompts).

Design decisions, in order of consequence:

1. **Bubble Tea v2 as the program loop, with all behavior in pure packages.** The TUI library is a thin shell. Reducer, theme, row building, tool formatting, keybinding resolution, and the check commands are plain Go functions with no terminal dependency, so they can be property-tested (Requirements 2.14, 15.6, 18.10, 19.5, 19.6).
2. **One reducer for all server state.** Every Event_Stream event, API response and user action becomes a `Msg`. `Reduce(State, Msg) (State, []Effect)` is pure. Effects (HTTP calls, timers, clipboard) run outside it. This makes convergence after `server.resync` (Requirement 19.5) a property of the reducer.
3. **The TUI does not import `internal/core`.** Requirement 19.8 allows only shared contract types. The embedded Core is started by `cmd/bellu`, which already imports the serve machinery, and is handed to the TUI as a `Launcher` interface.
4. **Parity is data-driven.** Theme values, tool labels, timeline row types and navigation destinations are compared against fixtures produced by the Web_App code, not against copies of its logic.
5. **The forbidden-term and parity checks are standalone commands** in `internal/tui/check`, run from `tools/tuicheck`, and wired into CI. They do not depend on the TUI runtime.

### Library choice

| Option | Fit | Verdict |
|---|---|---|
| **Bubble Tea v2** (`charm.land/bubbletea/v2`) with `charm.land/lipgloss/v2` and `github.com/charmbracelet/x/ansi` | Elm-style `Update`/`View` matches the reducer design. v2 has a cell-based renderer, built-in color downsampling, declarative views, high-fidelity keyboard and mouse input, and native clipboard support ([pkg.go.dev](https://pkg.go.dev/charm.land/bubbletea/v2), [v2 announcement](https://charm.land/blog/v2/)). MIT licensed. | **Chosen** |
| tcell + hand-written widgets | Full control, fewer dependencies. We would write the renderer, input decoding, bracketed paste, OSC handling and Windows console support ourselves. | Rejected: cost without a parity benefit |
| tview | Widget toolkit with its own state model. Retained-mode widgets conflict with a single reducer and make golden-frame tests harder. | Rejected |
| Hand-rolled ANSI + `x/term` | Smallest dependency set. Re-implements everything above, plus Windows. | Rejected |

Reasons for Bubble Tea v2 specifically:

- **Elm architecture.** `Update(msg)` receives key, mouse, resize, paste, focus and our own messages. The root model delegates to `store.Reduce`, so there is one place state changes.
- **Terminal lifecycle** (alternate screen, raw mode, mouse reporting, bracketed paste, restore on exit) is handled by the library and verified by Requirement 14 tests. We add our own signal and panic wrapper so restoration happens within 500 ms on every path.
- **Color profile and background detection.** v2 can downsample colors to the terminal profile and report the terminal background color, which supports Requirements 2.3, 2.4 and 2.8. Requirement 2.8 requires nearest color by Euclidean RGB distance with ties going to the lower palette index. The library's own downsampler is not guaranteed to match, so the TUI quantizes in `theme` itself and emits only colors already in the target depth.
- **Windows support** is part of the library, which Requirement 14.8 needs.
- **Property-test friendliness.** The root model is deterministic given a message sequence. A `termtest` harness drives it without a PTY and reads the resulting cell grid.

Dependencies added to `go.mod`: `charm.land/bubbletea/v2`, `charm.land/lipgloss/v2`, `github.com/charmbracelet/x/ansi`, `github.com/rivo/uniseg` (grapheme and width), `github.com/yuin/goldmark` (Markdown AST), `github.com/alecthomas/chroma/v2` (lexers only; colors come from our `syntax-*` tokens), Diffs come from the Core, so no diff library is added. Already present and reused: `pgregory.net/rapid` (property tests), `github.com/creack/pty` (PTY integration tests, terminal panel), `github.com/gorilla/websocket` (terminal endpoint). The exact module versions are pinned when the first task runs `go get`; the import paths above are the contract. If a pinned version differs in API from this document, the adapter packages (`term`, `render`) absorb it so the rest of the design is unchanged.

## Architecture

```mermaid
flowchart LR
  subgraph cmd/bellu
    T[tui.go: flags, Launcher, credential]
  end
  subgraph internal/tui
    APP[app: root model, router]
    STORE[store: State, Msg, Reduce, Effect]
    API[api: REST client + SSE]
    VIEWS[views: home, session, dialogs, panels, pages]
    TL[timeline: rows, tools, markdown]
    CMP[composer: editor, slash, mention, history, drafts]
    KEYS[keys: actions, bindings, leader]
    THEME[theme: loader, resolver, depth map]
    PREFS[prefs: tui config, env, state files]
    TERM[term: lifecycle, size, clipboard, notify]
    RENDER[render: width, ansi, layout]
  end
  CORE[(Core HTTP API + SSE)]
  WEB[(web theme + tool-format fixtures)]
  T --> APP
  APP --> STORE
  APP --> VIEWS --> TL
  VIEWS --> CMP
  APP --> KEYS
  VIEWS --> THEME
  APP --> TERM
  STORE -. effects .-> API --> CORE
  API -- events --> STORE
  PREFS --> APP
  WEB -. golden fixtures .-> THEME
  WEB -. golden fixtures .-> TL
```

### Data flow

```mermaid
sequenceDiagram
  participant Core
  participant SSE as api.EventStream
  participant App as app.Model
  participant R as store.Reduce
  participant V as views
  Core->>SSE: event (id, type, data)
  SSE->>App: tea.Msg(EventMsg)
  App->>R: Reduce(state, EventMsg)
  R-->>App: state', effects
  App->>App: run effects (HTTP, timers)
  App->>V: View(state', size, theme)
  V-->>App: cell frame (coalesced to <= 60 fps)
```

### Launch sequence (Requirement 1)

```mermaid
sequenceDiagram
  participant U as user
  participant C as cmd/bellu tui
  participant L as Launcher
  participant A as api.Client
  U->>C: bellu tui [flags]
  C->>C: validate flags (--session xor --continue), tty check
  alt --url given
    C->>A: dial url
  else core reachable at configured address
    C->>A: dial configured address
  else
    C->>L: Start(ctx) on 127.0.0.1:0
    L-->>C: address, stop()
    C->>A: dial address
  end
  A-->>C: GET /api/info ok within 10 s total (else exit non-zero)
  C->>App: run(Options, client, stop)
  Note over C: on exit path: restore terminal, then stop()
```

All of connect, including embedded start, shares one 10-second deadline (Requirement 1.9). On timeout or failure the terminal has not been switched to the alternate screen yet, so the error text is printed to the normal screen. The alternate screen is entered only after `GET /api/info` succeeds.

## Components and Interfaces

### Package layout

```
cmd/bellu/
  tui.go                  # `bellu tui` command: flags, tty check, Launcher, credential, exit codes
  tui_test.go
internal/tui/
  app/                    # root tea.Model, routing between Home/Session, dialog stack, frame coalescing
  api/                    # Client (REST), EventStream (SSE), request/response types
  wire/                   # JSON types the contract package does not already provide
  store/                  # State, Msg, Effect, Reduce, selectors
  theme/                  # token resolver, bellu.json loader, custom themes, depth quantizer, NO_COLOR
  render/                 # cell width, wrap/truncate, ANSI emit, layout helpers, spinner frames
  timeline/               # BuildRows, row render cache, markdown, syntax, diff layout, scrolling
  timeline/tools/         # tool renderers, tool formatter, grouping
  composer/               # editor buffer, undo ring, kill ring, slash, mention, paste chips, history, drafts
  keys/                   # Action registry, defaults, config parse, conflict detection, leader state machine
  views/                  # home, session, header, status strip, toasts, prompts, sidebar
  views/dialogs/          # model, agent, session list, theme, status, help, approvals, provider, search, palette, message actions, confirm
  views/panels/           # changes, files, context, background, queue, worktrees, schedules, artifacts, terminal
  views/pages/            # projects, customize, settings, security (findings, bom, scanners)
  prefs/                  # `tui` config section parse/serialize/validate, BELLU_ env overrides
  statefiles/             # history, favorites, drafts, sidebar state in the data directory
  term/                   # lifecycle guard, signals, size gate, clipboard (OSC 52 + commands), notifications, editor launch
  termtest/               # headless harness, cell-grid snapshot, golden compare
  check/forbidden/        # forbidden-term scanner
  check/parity/           # parity matrix checker
  fixtures/               # shared fixtures: sessions, theme-resolved, tool-labels, row-types, destinations
  parity/matrix.json      # the single Parity_Matrix document
tools/tuicheck/           # main package: `go run ./tools/tuicheck forbidden|parity`
```

`internal/archtest` gets a new rule (Requirement 19.8): any package under `internal/tui` and `cmd/bellu/tui*.go` may import from `internal/core` only `internal/core/httpapi/contract` and `internal/core/event` type declarations. If a needed wire type is absent there, it is declared in `internal/tui/wire`, never imported from another core package. The failure message prints the importing path and the imported path. The existing test in `internal/archtest` already walks imports with `go/parser`; the new rule reuses that walker.

### cmd/bellu/tui.go

```go
type tuiFlags struct {
    URL, Session, Prompt, Model, Agent string
    Continue bool
}

// Launcher starts an embedded Core. Implemented in cmd/bellu using the serve machinery.
type Launcher interface {
    Start(ctx context.Context) (addr string, stop func(), err error)
}
```

- Registered in `commands` in `cmd/bellu/cli.go` with a help line. The help text uses only Bellu naming and is scanned by the full-mode check (Requirement 18.6).
- Flag validation order: `--session` plus `--continue` → usage error naming both options, before any connection (1.12). Then tty check on stdin and stdout; if either is not a terminal, print the required message to stderr and exit non-zero with no control sequences (14.5).
- Address selection: `--url` → use it and never launch (1.3). Otherwise try the configured address (same resolution `bellu open` uses); if it is unreachable, call `Launcher.Start` on `127.0.0.1:0` (1.2).
- Credential (1.4, 1.11): the same Basic credential the other Core clients use. `serve.go` builds its authenticator from `cfg.Password` with user `bellucode`; `tui.go` reads the same configuration value through one shared helper and attaches it as HTTP Basic auth, as a request header. A `401` exits non-zero with "authentication failed" and never prints the credential.
- Exit codes: 0 normal, 1 runtime failure, 2 usage error. Signals (SIGINT, SIGTERM, SIGHUP; Windows console close and Ctrl+C) restore the terminal, stop the embedded Core, and exit non-zero within 500 ms (14.3, 1.2).
- `--session <id>`: `GET /api/session/{id}`; a 404 exits non-zero with the id in the message (1.13). `--continue`: list sessions of the current project, pick the greatest `updated`; none → Home_View with notice (1.13). `--prompt` is placed into the Composer of the first view with the cursor at end, not sent (1.7). `--model`/`--agent` are validated against `GET /api/model` and `GET /api/agent`; unknown values leave the previous selection and show a notice with the value (1.8, 1.14).

### api package

```go
type Client struct {
    base *url.URL
    http *http.Client       // no overall timeout; per-request contexts
    auth func(*http.Request)
}

func (c *Client) Info(ctx) (Info, error)
func (c *Client) Sessions(ctx, projectDir string) ([]Session, error)
func (c *Client) Session(ctx, id string) (Session, error)
func (c *Client) CreateSession(ctx, CreateSession) (Session, error)
func (c *Client) Messages(ctx, sessionID string) ([]Message, error)
func (c *Client) Prompt(ctx, sessionID string, PromptInput) error
func (c *Client) Command(ctx, sessionID, name, args string) error
func (c *Client) Shell(ctx, sessionID, cmd string) error
func (c *Client) Interrupt(ctx, sessionID string) error
func (c *Client) Fork / Revert / Unrevert / Compact / Export / Rename / Delete
func (c *Client) Permissions(ctx) ([]PermissionRequest, error)
func (c *Client) ReplyPermission(ctx, sessionID, requestID string, Reply) error
func (c *Client) Questions(ctx) ([]Question, error)
func (c *Client) ReplyQuestion / DismissQuestion
func (c *Client) PermissionRules / CreateRule / UpdateRule / DeleteRule
func (c *Client) Providers / ProviderAuth / ProviderLogin / PollLogin / Models / Agents / Commands / Skills / MCP
func (c *Client) Config(ctx) (Config, error); PatchConfig(ctx, patch) (Config, error)
func (c *Client) FindFiles(ctx, query string) ([]FileMatch, error)
func (c *Client) Upload(ctx, name string, r io.Reader) (Attachment, error)
func (c *Client) ComposerStatus(ctx, sessionID string) (ComposerStatus, error)
func (c *Client) Projects / AddProject / RemoveProject
func (c *Client) Findings / BOM / Scanners
func (c *Client) Terminal(ctx, sessionID string) (*websocket.Conn, error)

type EventStream struct { /* Run(ctx, out chan<- store.Msg) */ }
```

Endpoint paths and JSON shapes come from `api/openapi.json` and the contract package, not from memory. A unit test (`api/openapi_coverage_test.go`) loads `api/openapi.json` and fails if a path the client calls is absent, which keeps the client honest when the Core changes. Every method takes a `context.Context`, maps non-2xx to `*APIError{Status, Code, Message}`, and never includes request credentials in errors (11.12).

**EventStream** (Requirement 13):

- `GET /api/event` with `Accept: text/event-stream`. On reconnect, send `Last-Event-ID: <last id>` when at least one event with an id was received (13.5). The server writes ids only for replayable ring events and heartbeats carry no id, so the client records only events that carry an `id:` line.
- Parser handles `id`, `event`, `data` (multi-line), comments and `retry`. A frame without a known event type is delivered as `UnknownEvent` and ignored by the reducer.
- Reconnect backoff: 1 s, doubling after each failure to a 30 s cap, unlimited attempts; reset to 1 s on success. Backoff state is a pure function `NextDelay(failures int) time.Duration` (property-tested).
- Liveness: the Core sends `server.heartbeat` at most 30 s apart (`event.HeartbeatInterval`). If no bytes arrive for 2×30 s the stream is torn down and reconnected.
- Output: `ConnState{Connected|Reconnecting}` messages and `EventMsg{ID, Type, Data json.RawMessage}`. The first event after (re)connect is `server.connected`; a following `server.resync` triggers a full reload (13.6).

### store package: state, messages, reducer

```go
type State struct {
    Conn        ConnState
    Route       Route                 // Home | Session{ID} | Page{Kind}
    Sessions    map[string]*SessionState
    SessionList []SessionSummary      // current project, sorted by updated desc
    Projects    []Project
    Agents      []Agent; ActiveAgent string
    Models      ModelCatalog; Selection ModelSelection  // model, effort
    Recent      []ModelRef            // <= 5
    Favorites   map[ModelRef]bool
    Prompts     PromptQueues          // permissions, questions in arrival order
    Pending     map[string]int        // sessionID -> pending prompt count (badge)
    Toasts      []Toast
    Dialogs     []DialogState         // stack; top receives keys
    Prefs       prefs.Prefs
    Theme       ThemeState            // active name, mode, terminal background
    Size        Size
    Setup       SetupStatus
    Update      *UpdateBanner
}

type SessionState struct {
    Meta      Session
    Order     []string                // message ids in Core order
    Messages  map[string]*Message     // each holds ordered Parts
    Status    AgentState              // idle|busy|waiting_permission|waiting_answer|error
    Reverted  *Revert
    Queue     []QueuedPrompt          // <= 20
    Compacting bool
    Loading   LoadState
    Scroll    ScrollState
    Expand    ExpandState             // reasoning, tools, timestamps, per-row
    Draft     string
}
```

`Reduce(State, Msg) (State, []Effect)` handles one case per Event_Stream event type:

| Event | Reducer action |
|---|---|
| `server.connected` | `Conn=Connected`, reset backoff, effect: load pending permissions and questions (8.10) |
| `server.heartbeat` | refresh liveness timestamp only; no re-render |
| `server.resync` | effects: reload open session messages, permissions, questions; replace timeline (13.6, 4.12) |
| `session.created` / `session.deleted` | update `SessionList`; deleted open session → route Home |
| `session.idle` | `Status=idle`; toast if not the open session (13.9) |
| `session.error` | append error row, error toast truncated to 200 chars (13.7) |
| `message.updated` | upsert message meta; mark only that row dirty (4.1) |
| `message.part.updated` | upsert part, or append delta to a text part in arrival order (4.4); mark one row dirty |
| `message.removed` | remove message and its row |
| `permission.requested` / `permission.replied` | add or remove prompt; recompute badge (8.1, 8.4, 8.13) |
| `question.asked` / `question.replied` | add or remove prompt (8.6) |

Part updates carry either a full part or a delta; the exact field names are confirmed against `api/openapi.json` and `internal/core/event/types.go` when `wire` is written. The reducer keeps per-part accumulated text so a full part replacing a delta-built part is a plain overwrite, which is what makes reload and live paths converge.

Effects are data (`Effect{Kind, Args}`), executed by `app`. Results return as Msgs. This keeps `Reduce` deterministic, and tests inject a fake effect runner.

### Timeline package

**Row model.** `BuildRows(messages []Message, opts RowOpts) []Row` is pure and mirrors `web/packages/app/src/session/logic/rows.ts`. Row kinds: `user`, `assistant_text`, `reasoning`, `tool`, `tool_group`, `diff`, `error`, `status`, `empty`, `generic` (unknown part type, 4.15). Each row has a stable `ID` (message id + part id) and a `Version` bumped when its source part changes.

**Row types parity.** A fixture generator in the web package (`web/packages/app/test/tui-fixtures.ts`, run by `pnpm`) writes `internal/tui/fixtures/<name>.rows.json` containing, for each fixture session, the web `rows.ts` output reduced to `[ {kind, id} ]`, the tool display labels from `tool-display.ts`/`tool-format.ts`, and the navigation destination list. Go tests compare `BuildRows` output, `tools.Label()` output and `views.Destinations()` against these files. Differences name the fixture session and item (16.7). The fixtures are committed; CI re-generates and fails on drift.

**Render cache and virtualization** (Requirement 17). Rows render to `[]styledLine` keyed by `(row.ID, row.Version, width, themeID, expandFlags)`. The viewport keeps a prefix-sum of row heights, and only rows intersecting the viewport (plus one screen of overscan) are rendered. An LRU bounds cached rendered rows (default 400) so 5,000 messages stay below 300 MB: parsed messages stay in memory, rendered lines do not. A streamed delta invalidates one cache entry and updates one height in the prefix sum (O(log n) with a Fenwick tree), which gives the 50 ms bound on 500 rows (4.13).

**Scrolling** (4.5–4.7). State is `ScrollState{AnchorRow, AnchorLine, Pinned bool}`. Pinned means at bottom; new content keeps the last line visible. When not pinned, the anchor row and line stay fixed while heights above change, and `NewBelow=true` drives the indicator. Page, half-page, first and last are pure functions `Scroll(state, total, viewport, Action) state` clamped to `[0, total-viewport]`.

**Markdown** (4.3). goldmark parses to an AST; a renderer emits styled, wrapped lines. Supports headings 1–6, emphasis, strong, ordered/unordered lists nested to 5 levels, block quotes, links, tables, inline code, fenced code. Fenced code highlighting uses chroma lexers for the languages the Web_App highlights (list read from the web highlighter config into a fixture) and maps chroma token types to `syntax-*` tokens. Streaming text re-parses only the trailing incomplete block, following the idea in `md-block-stream.ts` and `md-heal.ts`.

**Diff layout** (7.5, 7.6). `RenderDiff(diff, width, tokens)` returns split when `width >= 120`, else unified. Line numbers, `diffAdd` and `diffDelete` colors. The layout is a function of width only, so a resize across 120 re-renders from the same diff data and keeps its content (checked as a property). Under `NO_COLOR` additions and deletions use `+`/`-` markers and bold or reverse attributes.

**Tool renderers** (`timeline/tools`). A registry maps names to renderers, copying the key set of `TOOL_RENDERERS` in `web/packages/app/src/session/tools/registry.ts`:

```go
var Registry = map[string]Renderer{
    "read": Read, "write": Edit, "edit": Edit, "patch": Edit,
    "shell": Shell, "subagent": Subagent, "task": Subagent,
    "artifact": Artifact, "codemode": Codemode,
    "list": List, "glob": List, "grep": List,
    "webfetch": Fetch, "websearch": Fetch,
    "worktree": ActionResult, "schedule": ActionResult,
    "skill": Skill, "question": Question, "todo": Todo,
}
type Renderer func(v ToolView, ctx RenderCtx) []Line
```

Unknown names use `Generic` (name, input summary ≤ 200 chars, output). `ToolView` has status `pending|running|completed|error`, input JSON, output, error, timings, child session id. Behavior:

- **Labels** come from `tools.Label(name, status)`, a port of `tool-display.ts`/`tool-format.ts`, validated against the label fixture. Note `todo` displays as `todowrite` in the Web_App; the port keeps that.
- **Running** shows a spinner (frame from a tick counter in state, 100 ms) and the running label (7.3).
- **Error** shows an error card, message in the `error` token, input still visible (7.4).
- **Shell** shows command, working directory, exit status, output; truncates beyond the line limit (default 10, range 1–1000) and shows an expand action with hidden count; toggling returns to truncated (7.7, 7.8).
- **Todo** shows one row per item with distinct markers: `[ ]` pending, `[~]` in progress, `[x]` completed (plus color).
- **Subagent** shows name and status; activation opens the child session, or shows "no child session" (7.10–7.12).
- **Grouping**: consecutive read/list/glob/grep calls of the same kind with no other row between merge into one collapsed `tool_group` with count (7.13), as `tool-group.tsx` does.

### Composer package

- **Buffer**: gap-free rune/grapheme buffer up to 100,000 characters (inserts beyond the limit are truncated with a notice). Cursor moves by grapheme, word, line, buffer. Selection range. Undo/redo ring of 200 edit steps (≥ 100 required), with coalescing of consecutive typed characters. Kill ring and yank.
- **Chips**: an element list over the buffer, where text runs, mention chips, attachment chips and paste chips are atoms. A paste over 5 lines becomes a paste chip showing the line count and storing the full text; submit expands it (5.11). A mention chip is `@name` linked to a file or agent target (5.7).
- **Submit** (5.2): non-whitespace text or ≥ 1 chip → `Client.Prompt`, clear on acceptance. Whitespace-only without chips: no call, input unchanged. First-character `!` → `Client.Shell` (5.9). Leading `/` with a known command → `Client.Command` with name and remaining text (5.5). Failure keeps text, mentions and chips and shows the Core reason (5.16).
- **Slash popup** (5.4): command list loaded once per session from `GET` commands (including skills), filtered in memory per keystroke (well under 100 ms), capped at 50, empty-state row. `Esc` or deleting the `/` closes it.
- **Mention popup** (5.6): query `Client.FindFiles` with a 50 ms debounce and request cancellation; results merged with agents; cap 50; empty-state row. The 100 ms bound applies to filtering of cached results; the network round trip is shown as a loading row.
- **History** (5.8): last 100 prompts per project in `statefiles`. At the ends the input is unchanged.
- **Drafts** (5.13): per-session draft saved by a 1-second trailing debounce, restored on open.
- **Queue** (5.14): while busy, prompts go to the Core queue (cap 20). At 20, text is kept and an error appears. The queue panel lists them in submission order.
- **External editor** (5.12, 5.18): resolve `EDITOR`, write to a temp file, suspend the program (`tea.ExecProcess`), read back. Unset/empty, start failure or non-zero exit leaves input unchanged with an error naming the cause.
- **Upload** (5.10, 5.17): pasted image bytes or a path to an image/document goes to `Client.Upload`; the chip appears only after success; failures leave the text unchanged.
- **Status** (5.15): agent, model, effort, context usage from `Client.ComposerStatus`, refreshed on relevant events within 1 s.

### Keys package

```go
type Action string // "app.palette", "session.new", "model.list", "agent.next", ...
type Binding struct{ Action Action; Seqs []KeySeq; Ctx Context }
func Defaults() []Binding
func Resolve(defaults []Binding, user map[Action][]string) (Resolved, []Diagnostic)
```

- A `KeySeq` is one chord or `<leader> chord`. Parsing accepts `ctrl+x`, `alt+b`, `shift+tab`, `esc`, `pgup`, function keys. Unparseable strings and unknown actions become `Diagnostic{Invalid}`, the entry is ignored, and the default stays (12.4). Two actions on one key in one context become `Diagnostic{Conflict, A, B, Key}`; the later action keeps its default (12.5). Diagnostics are shown once at startup and the TUI starts normally.
- **Leader state machine** (12.10): `Idle → Armed(deadline = now+2s)`. A matching second key runs the action; any other key or the deadline cancels, discards the pending key, and never reaches the Composer. Time is injected, so the deadline is tested with a fake clock.
- **Contexts**: global, home, session, dialog. While a dialog is open, key routing goes to the dialog, and session shortcuts do not run (12.7). `esc` closes and discards the unconfirmed selection.
- **Default bindings.** Leader `ctrl+x`; palette `ctrl+p`; submit `enter`; newline `shift+enter` (and `ctrl+j` where the terminal cannot report shift+enter); next/previous agent `tab` / `shift+tab`; history `up` / `down` at buffer edges; interrupt `esc`; page `pgup`/`pgdn`; half page `ctrl+u`/`ctrl+d`; first/last message `home`/`end` while the timeline is focused. Leader sequences: new session `<leader>n`, session list `<leader>l`, model list `<leader>m`, agent list `<leader>a`, cycle recent model `<leader>M`, theme list `<leader>t`, status `<leader>s`, help `<leader>h`, undo `<leader>u`, redo `<leader>r`, compact `<leader>c`, export `<leader>x`, editor `<leader>e`, toggle sidebar `<leader>b`, home `<leader>g`, search `<leader>/`, toggle thinking `<leader>k`, toggle tool detail `<leader>o`, toggle timestamps `<leader>i`, exit `<leader>q`; copy `ctrl+shift+c` with `<leader>y` as a fallback binding on a different action entry. Each action has exactly one default (12.3); the copy fallback is a second *context* binding, not a second default, and is documented as such. The Web_App set (home, sidebar, search) maps to the chord that `web/packages/app/src/shell/logic/shortcuts.ts` uses when a terminal can express it, otherwise to the leader sequence above; a test compares the two tables and fails on an unlisted difference.
- `Palette` lists every `Action` with its current key (empty if none) and ranks fuzzy matches by score (12.1). Help lists the same data (12.6).
- **Mouse** (12.8, 12.11): click on list rows, dialog options, wheel on the timeline, click to focus the Composer. With mouse disabled in prefs, mouse reporting is not enabled and any mouse message is dropped.
- **Clipboard** (12.9, 12.12): `term.Copy(text)` tries OSC 52, then a platform command (`pbcopy`, `wl-copy`, `xclip`, `xsel`, `clip.exe`). OSC 52 has no acknowledgement, so "unsupported" is decided from `$TERM`/`$TERM_PROGRAM` capability data plus the command fallback; if neither route is usable, or the command exits non-zero, an error toast appears within 1 s and the selection is kept.

### Theme package

Source of truth: `web/packages/ui/src/brand/themes/bellu.json`, embedded with `//go:embed` after being copied into `internal/tui/theme/bellu.json` by a `go generate` step that CI verifies is up to date (a test compares the file bytes with the web one). The file has `light` and `dark`, each with `palette`, `overrides` and `v2Overrides`.

Resolution:

1. Build a map from `v2Overrides` (e.g. `v2-pink-800: #c83d8bff`), then `palette`, then `overrides` (e.g. `syntax-keyword: var(--v2-pink-800)`). Overrides win over palette (Requirement 2.1: override values applied over base values).
2. A value of the form `var(--name)` is resolved by following the chain, with cycle detection (a cycle is a theme error).
3. Hex values are `#rgb`, `#rrggbb` or `#rrggbbaa`. An alpha below `ff` is composited over the mode's `surface-base`. This composite rule is an assumption that the theme parity fixture verifies; if the web resolver composites differently, the fixture fails and the rule is changed to match the web, because the web value is the oracle (2.14).
4. The result is `map[Token]RGB` per mode. Token names equal the Web_App's (2.1).

Parity fixture: a web-side script resolves every token for both modes using the real Web_App theme code and writes `internal/tui/fixtures/theme-resolved.json`. The Go test requires equality at truecolor for every token and mode (2.14).

**Depth mapping** (2.8): `Quantize(rgb, depth)` returns the palette entry with minimal squared Euclidean RGB distance, ties to the lower index. 256-color mode searches indices 16–255 plus 0–15 using xterm's standard RGB values; 16-color mode searches 0–15. Totality: every token yields a color at every depth (19.6).

**Mode selection** (2.3–2.7): background comes from the terminal's background report. If none arrives within 1 s of start, use dark (2.4). `system` follows the report; a later report switches palette within 100 ms. The theme Dialog writes `theme.mode` through `PatchConfig` and applies the mode immediately; a failed write keeps the mode for this run and shows "mode was not saved" (2.6). The TUI reads the same Core config key the Web_App writes and applies changes pushed by the config-reload path without restart (2.7).

**Custom themes** (2.9–2.11): JSON files in the same schema from the TUI themes directory in the data directory. Missing tokens fall back to Bellu values for the active palette; unreadable, invalid JSON, or invalid hex values keep the previous theme and show an error naming the file.

**NO_COLOR** (2.13): when `NO_COLOR` is non-empty, the renderer emits no color escape sequences, and uses attributes and symbols for focus (reverse), selection (reverse plus `>`), additions (`+`), deletions (`-`) and errors (bold plus `!`). Attributes are SGR 1/4/7, not color.

### Views, dialogs, panels, pages

- **Home_View** (Req 3): logo, Composer, absolute project path, version, up to 10 sessions sorted by `updated` desc with relative age. Selection moves by one without wrapping and stays visible. Empty state, error state with retry on stream reconnect or refresh key, provider-missing notice, setup status. Creating a session from the Home prompt: `CreateSession`, route to Session_View, send the first message; on failure stay on Home and keep text (3.7–3.9). Minimum 40×12 layout keeps Composer and version visible (3.13).
- **Session_View** (Reqs 4, 9, 13): header (title with ellipsis, project, agent, model, context percent), Timeline, status strip, Composer, optional sidebar and panels.
- **Status strip** (13.1, 13.2): derived from state by `StatusStrip(state)`, a pure function ported from `status-strip.ts`. Context percent is `clamp(round(used/limit*100), 0, 100)`; missing limit or usage shows a placeholder (`--%`).
- **Dialogs**: palette, model, agent, session list, theme, status, help, approvals, provider connection, search, message actions, confirm, rename. Each is a `Dialog` with `Update(Msg)` and `View()`; the stack top gets all keys. Model dialog groups Favorites, Recent (≤ 5, excluding favorites), then others; filters case-insensitively on provider or model name; empty-result message keeps the search text (6.3–6.5). The effort control lists only levels the model supports in the Core's order; when the model changes and the current level is unsupported, choose the nearest supported level in order, lower on ties, and show a notice (6.9, 6.14).
- **Permission and question prompts** (Req 8): rendered above the Composer and block it only for key capture, not for scrolling. Pending prompts are a FIFO list keyed by request id; reload replaces by id (8.10). Replying removes after the Core accepts; failure keeps the prompt open (8.3). `permission.replied` from another client removes the prompt without sending a reply (8.4). File-edit permissions show the diff with diff tokens (8.5). Questions support single or multiple choice and free text; submitting nothing keeps the prompt open with "an answer is required" (8.9).
- **Sidebar and navigation** (Req 10): destinations Home, Session, Projects, Customize, Settings, Security Findings, Security BOM, Security Scanners, in Web_App route order, reachable from the palette and search dialog. Sidebar state persists in `statefiles`; under 100 columns it is hidden by default and appears as an overlay that closes on session select or cancel (10.2, 10.3). Search groups sessions, files, commands, destinations, 50 per group, updated within 200 ms (10.4). Panels (changes, files, context, background, queue, worktrees, schedules, artifacts) are reachable from the palette; `esc` returns focus to the Composer with content and scroll unchanged (10.5, 10.12). The terminal panel uses `Client.Terminal` (WebSocket), forwards keys and resize, and detaches on the panel-close shortcut; failures show an error and leave Session_View usable (10.7). Security severity colors: critical/high `error`, medium `warning`, low/info `info` (10.9). Each destination, panel and search group handles a failed request with an error naming it and a retry action, keeping data already shown (10.11).
- **Settings and providers** (Req 11): pages General, Appearance, Models, Providers, Security knowledge graph, Projects, MCP, Plugins, Skills, Saved approvals in Web_App order and labels (compared with `fixtures/settings-pages.json`; Requirement 11.1 follows the Web_App, which has no Account page). Credentials are entered in a masked field. Login flows display URL and code, poll every 2 s, stop on success, failure, cancel or 10 minutes (11.5). A completed login marks the provider connected and refreshes models. Writes go through `PatchConfig` and show the Core-returned value; validation errors appear next to the field and keep the old value (11.9, 11.11). `Mask(secret)` returns only bullets plus at most the last 4 characters; every place that formats errors or logs passes values through a redactor (11.12).
- **Toasts** (13.8): max 3 visible; non-error toasts expire after 5 s; error toasts persist until dismissed; at the limit the oldest non-error toast is dropped. Selection of which to drop is a pure function.
- **Notifications** (13.10): when enabled and the terminal reports unfocused (focus reporting), emit one BEL or one OSC 9/777 desktop notification per event, none while focused.
- **Update banner** (13.13): shown from the Core's update info with the version; dismissed state lives in memory for the run.

### term package: lifecycle and sizing

- `Guard` wraps program start and stop: on exit by any path it restores the screen, cursor, raw mode, mouse and bracketed paste within 500 ms. A deferred recover turns panics into: restore, write message and stack to a log file under the data directory, print the path to stderr, exit non-zero; if the log cannot be written, print message and stack to stderr (14.4).
- Size gate: below 60×16 the app renders only the size warning (current size and the 60×16 minimum) and keeps Composer content and timeline position in state; at or above, it re-renders the previous view within 100 ms (14.7, 14.9, 14.10).
- Resize: layout is a pure function of size, so the Composer text and cursor are untouched; the timeline keeps its anchor row, or stays pinned if it was pinned (14.2).
- `render.Width(s)` uses `uniseg` grapheme clusters: East Asian wide and emoji clusters are 2 cells, combining marks 0. `Truncate` and `Wrap` never exceed the width (14.6).
- Frame coalescing: renders are driven by a 16 ms ticker only when state is dirty, which caps redraws at 60 per second (17.3). Idle (heartbeats only) produces no renders and no timers other than the 30 s liveness check, which keeps CPU below 2% of a core (17.4).

### prefs and statefiles

`prefs.Prefs` mirrors the `tui` config section:

| Key | Domain |
|---|---|
| `theme` | name of an installed theme |
| `theme_mode` | `light` \| `dark` \| `system` |
| `keybindings` | map action → one or more key sequences |
| `leader` | one key chord |
| `mouse` | bool |
| `scroll_speed` | int 1–20 |
| `diff_layout` | `unified` \| `split` |
| `tool_output_lines` | int 1–1000 |
| `timestamps` | bool |
| `thinking` | bool |
| `notifications` | map name → bool |

Precedence per key: `BELLU_TUI_*` env var, then the config file, then the built-in default. A wrong type or out-of-domain value at one level is ignored with a warning naming the key and the next lower level is used (15.7). Unknown keys in the section are ignored with one warning each (15.4). `Parse(map[string]any) (Prefs, []Warning)` and `Marshal(Prefs) map[string]any` are inverse on valid values (15.6). Writes use `PatchConfig` and apply within 200 ms of confirmation; failure or 10 s without reply keeps the old value and shows "preference was not saved" (15.1, 15.8). State files (history, favorites, drafts, sidebar) live in the Bellu Code data directory; if it cannot be read or written, state stays in memory and one notice is shown (15.5, 15.9).

Environment variable naming: all use the `BELLU_` prefix, for example `BELLU_TUI_THEME_MODE`, `BELLU_TUI_MOUSE`, `BELLU_TUI_SCROLL_SPEED`.

### Forbidden-term check (Requirement 18)

`internal/tui/check/forbidden` provides:

```go
type Mode int // Fast, Full
type Match struct{ Target, Where string; Line int; Offset int64 }
func Pattern() *regexp.Regexp
func Scan(ctx, Options) (Result, error)
```

- **Pattern construction.** The pattern is assembled at run time from two fragment constants stored in a form that does not spell the term: each word is held as a slice of rune code points (or XOR-obfuscated bytes) and joined as `<word1>[\s_-]*<word2>` with `(?i)`. This covers no separator and any run of spaces, hyphens or underscores (18.2). The check source and its tests never contain the term; tests build their inputs from the same fragments (18.3, 18.10). A self-test greps the check's own directory with the built pattern and expects zero matches.
- **Fast mode** (18.13): walk TUI_Scope source files with a bounded worker pool, read in 64 KiB chunks with overlap equal to the longest possible match window, skip `go.sum` and third-party license notice files in vendored directories, include `go.mod` (18.8). Names of files and directories are matched too (18.1). Target: 5,000 files / 100 MB in under 30 s, tested with a synthetic tree. Memory-mapped or chunked reads avoid loading large files fully.
- **Scope definition**: `internal/tui/**`, `cmd/bellu/tui*.go`, `tools/tuicheck/**`, `testdata/tui/**`, `docs/tui/**`, the TUI entries in `Makefile`, `.github/workflows/*` and release config, plus the embedded theme file. The list is a Go slice in `scope.go`, with a test that fails if a new `internal/tui/*` directory is not covered by a glob. Adapted or copied files (18.9) are covered by the same globs, so they are scanned like any other file.
- **Full mode** (18.6): in addition scans (a) strings embedded in the compiled `bellu` executable (built to a temp path or given via `--binary`), (b) the captured output of `bellu tui --help`, (c) TUI files in the release archive (zip or tar.gz, entry by entry). Binary and archive matches report the entry name and byte offset (18.4).
- **Output and exit codes** (18.4, 18.5, 18.12): each match prints `path:line` (or `entry@offset`). After all targets are scanned, exit 1 if any match, otherwise 2 if any target was unreadable (printed with name and reason; scanning continues), otherwise 0. Match plus unreadable target exits 1.
- **CI** (18.7): `ci.yml` runs `go run ./tools/tuicheck forbidden --mode=full` whenever a path in the TUI scope changes, and the job is a required status check.

### Parity matrix check (Requirement 16)

`internal/tui/parity/matrix.json` is the single Parity_Matrix:

```json
{ "rows": [
  { "id": "R-001", "capability": "Full-screen session timeline", "source": "reference-tui",
    "mapping": { "requirements": ["4.1","4.2"], "tests": ["TestBuildRowsOrder"], "exclusion": "" } }
] }
```

`check/parity` validates, and `go run ./tools/tuicheck parity` exits 0 when every row passes (16.3):

- unique row `id`; non-empty `capability`; `source` in {`reference-tui`, `web-app`};
- every row has at least one of `requirements`, `tests`, or an `exclusion` whose length is 20–500 characters;
- every `requirements` entry resolves against `.kiro/specs/bellu-code-tui/requirements.md` (a requirement number `N` exists as `### Requirement N`; `N.M` exists as the M-th acceptance criterion of Requirement N);
- every `tests` entry resolves against `go test -list '.*' ./internal/tui/... ./cmd/bellu/...`;
- no forbidden term anywhere in the file (the matrix is in the TUI_Scope, so the forbidden scanner covers it, and the checker also invokes it on the matrix directly, 16.6).

Failures print the row id and the rule (`no-mapping`, `duplicate-id`, `exclusion-length`, `unresolved-requirement:<ref>`, `unresolved-test:<name>`), then exit non-zero (16.4, 16.5). The matrix has one row per Reference_TUI capability and per Web_App capability named in Requirements 1–15; coverage of the requirement list by rows is itself checked by a test that extracts capability anchors from requirements headings.

## Data Models

```go
type Session struct {
    ID, Title, ProjectDir string
    ParentID   string
    Created, Updated time.Time
    Busy bool
    Revert *Revert
}
type Message struct {
    ID, SessionID, Role string
    Created time.Time
    Parts []Part               // part order
    Error *MessageError
}
type Part struct {
    ID, Type string             // text, reasoning, tool, diff, file, ... unknown types allowed
    Text string
    Tool *ToolPart              // name, status, input(json), output, error, start/end, childSessionID
    Raw  json.RawMessage        // kept for unknown types and "view raw content"
}
type PermissionRequest struct {
    ID, SessionID, Tool, Target string
    Diff *FileDiff
}
type Question struct {
    ID, SessionID, Text string
    Options []Option
    Multiple bool
}
type ModelRef struct{ Provider, Model string }
type Model struct {
    Ref ModelRef; Name string
    Efforts []string           // Core order; empty means no effort setting
    ContextLimit int
}
type ComposerStatus struct { Agent, Model, Effort string; Used, Limit int }
type Theme struct {
    Name string
    Light, Dark map[Token]RGB
}
type Prefs struct { /* see prefs table */ }
type ParityRow struct { ID, Capability, Source string; Mapping Mapping }
```

State files (JSON, in the data directory under `tui/`): `history.json` (per project, ≤ 100 prompts), `favorites.json` (a cache of the favorites; the Core config is the source of truth and a toggle updates the cache only after the Core confirms, 6.12), `drafts.json` (session id → text), `ui.json` (sidebar open). Writes are atomic (temp file plus rename).

Wire types come from `internal/core/httpapi/contract` where present and from `internal/tui/wire` otherwise. Unknown JSON fields are ignored; unknown part types are preserved in `Raw` so the generic row can show the type name (4.15).

## Correctness Properties

*A property is a characteristic or behavior that should hold true across all valid executions of a system-essentially, a formal statement about what the system should do. Properties serve as the bridge between human-readable specifications and machine-verifiable correctness guarantees.*

Reflection applied to the prework: the per-criterion properties for list filtering (5.4, 5.6, 9.2, 10.4) became one filter property; the three toggle criteria (4.8–4.10) became one; scroll pinning, anchoring and shortcut clamping (4.5–4.7) became one scroll property; the status strip and header percent (9.21, 13.1, 13.2) share one; resize, size gate, sidebar default and no-clipping (10.3, 14.2, 14.7, 14.9, 14.10) share one layout property; reload merging, FIFO, external-reply and badge (8.1, 8.2, 8.4, 8.10, 8.13) share one prompt-queue property; the reducer convergence property subsumes the resync-specific criteria (4.12, 13.6). Criteria classified EXAMPLE, INTEGRATION or SMOKE in the prework are covered in the Testing Strategy, not here.

### Property 1: Launch flags are validated before any connection

*For any* combination of `bellu tui` flags, if both `--session` and `--continue` are present the command fails with a message naming both options and makes no connection attempt; and *for any* flag set containing `--url`, the Launcher is never invoked.

**Validates: Requirements 1.3, 1.12**

### Property 2: Theme resolution applies overrides over base and resolves every reference

*For any* theme with a palette, overrides and v2Overrides whose `var(--x)` references form no cycle, resolution yields a concrete color for every token, a token present in `overrides` takes the override value rather than the palette value, and a token missing from a custom theme takes the Bellu_Theme value for the active palette.

**Validates: Requirements 2.1, 2.10**

### Property 3: Truecolor theme parity with the Web_App

*For any* token in the Bellu_Theme and *for any* mode (light, dark), the color the TUI computes at truecolor depth equals the value in the web-resolved fixture for that token and mode.

**Validates: Requirements 2.14**

### Property 4: Depth quantization picks the nearest color, ties to the lower index

*For any* RGB value and *for any* depth in {256, 16}, `Quantize` returns the palette entry whose squared Euclidean RGB distance to the input is minimal, and among entries at equal minimal distance the one with the lowest palette index.

**Validates: Requirements 2.8**

### Property 5: Theme loading is total across depths

*For any* valid theme file and *for any* depth in {truecolor, 256, 16}, loading produces a color for every Theme_Token in both modes.

**Validates: Requirements 19.6, 2.8**

### Property 6: Invalid custom themes never replace the active theme

*For any* custom theme input that is unreadable, not valid JSON, or has a token value that is not a valid hex color, the active theme is unchanged and an error naming the file is produced.

**Validates: Requirements 2.11**

### Property 7: NO_COLOR output contains no color escape sequences

*For any* rendered frame while `NO_COLOR` is non-empty, the emitted byte stream contains no SGR color parameters (30–37, 38, 39, 40–47, 48, 49, 90–97, 100–107), and focus, selection, additions, deletions and errors each differ from plain text by an attribute (SGR 1, 4 or 7) or a symbol.

**Validates: Requirements 2.13**

### Property 8: Home session list is the ten most recent, in order, within width

*For any* list of sessions and *for any* width, the Home_View lists at most 10 sessions in non-increasing `updated` order, every title is truncated with an ellipsis only when it exceeds the row width and no row exceeds the width; selection movement changes the index by exactly one and never leaves `[0, n-1]`; and submitting a whitespace-only prompt never issues a create-session call.

**Validates: Requirements 3.2, 3.5, 3.9**

### Property 9: A part update changes only its own row

*For any* session state and *for any* single `message.updated` or `message.part.updated` event, the rendered lines of every row other than the row containing the changed message or part are identical before and after reduction.

**Validates: Requirements 4.1**

### Property 10: Row order follows message and part order; unknown parts render generically

*For any* list of messages whose parts have arbitrary type strings, `BuildRows` emits rows in message order and part order, emits exactly one row for each unknown-type part showing its type name, and still emits all later rows.

**Validates: Requirements 4.2, 4.15**

### Property 11: Streamed deltas concatenate in arrival order

*For any* text and *for any* split of it into deltas applied in order, the text part after reduction equals the original text, with no text lost or reordered.

**Validates: Requirements 4.4**

### Property 12: Scrolling keeps its guarantees

*For any* sequence of row-height changes, appends and scroll actions: when pinned to the bottom the last line of the newest row is visible after each update; when not pinned the first visible line is unchanged by appended content and the new-content indicator is set; and every page, half-page, first and last action moves by the specified amount clamped to `[0, total-viewport]`.

**Validates: Requirements 4.5, 4.6, 4.7**

### Property 13: Visibility toggles are expand-all-or-collapse-all

*For any* vector of collapsed/expanded flags (reasoning blocks, tool rows) and *for any* timestamp visibility, the toggle expands all when at least one is collapsed and collapses all when all are expanded, and the timestamp toggle flips visibility.

**Validates: Requirements 4.8, 4.9, 4.10**

### Property 14: Resync converges to a fresh load

*For any* sequence of 1 to 200 Event_Stream events the Core can emit for one session, applying the sequence, then `server.resync`, then a reload of the messages produces the same Timeline rows as a fresh load of the same session.

**Validates: Requirements 19.5, 4.12, 13.6**

### Property 15: Composer edits are reversible and bounded

*For any* sequence of edit operations on the Composer buffer, the buffer never exceeds 100,000 characters, and undoing every undoable step (within the history depth) returns the original text; redo after undo restores the edited text.

**Validates: Requirements 5.1**

### Property 16: Submission rules

*For any* input: a whitespace-only string with no chips sends nothing and leaves the input unchanged; for any command name and argument text, parsing `/name args` returns that name and args; and for any pasted text longer than 5 lines, the payload sent on submit equals the original text exactly.

**Validates: Requirements 5.2, 5.5, 5.11**

### Property 17: List filters return only matching entries, capped, with an empty state

*For any* list of candidates and *for any* query, the slash list, mention list, session search and search dialog groups return only entries that match the query by the stated rule, at most 50 per group, and an empty-state row exactly when no entry matches.

**Validates: Requirements 5.4, 5.6, 9.2, 10.4**

### Property 18: History navigation and drafts round-trip

*For any* history of up to 100 prompts, moving to previous `k` times then next `k` times returns the original input, moving past either end leaves the input unchanged; and *for any* draft text, saving it for a session and reopening that session restores the same text.

**Validates: Requirements 5.8, 5.13**

### Property 19: The prompt queue holds the first 20 in order

*For any* sequence of submissions while the session is busy, the queue contains the first 20 accepted prompts in submission order, and each later submission is rejected with its typed text kept.

**Validates: Requirements 5.14**

### Property 20: Agent and recent-model cycling wrap and are stable at one

*For any* agent list of length n ≥ 2, n applications of next-agent return to the starting agent and previous-agent inverts next-agent; for n < 2 the active agent is unchanged. For any recent-model list of length m ≥ 2 (at most 5), m cycles return to the start; for m < 2 the model is unchanged and a notice is produced.

**Validates: Requirements 6.1, 6.2, 6.7, 6.8**

### Property 21: Model dialog grouping, filtering and effort listing

*For any* model catalog, favorites and recents: groups appear in the order Favorites, Recent, others; Recent has at most 5 entries and none is a favorite; a non-empty search shows exactly the models whose provider or model name contains the text ignoring case; and the effort control lists exactly the model's efforts in the Core's order, or none when the model reports none.

**Validates: Requirements 6.3, 6.4, 6.5, 6.9, 6.10**

### Property 22: Effort fallback picks the nearest supported level

*For any* ordered list of supported levels and *for any* current level, the selected level is the supported level with the least index distance to the current level in the Core's order, choosing the lower index on ties.

**Validates: Requirements 6.14**

### Property 23: Tool labels and generic summaries match the Web_App

*For any* of the 19 tool names, *for any* status and input, the TUI display label, path and running label equal the web fixture; and *for any* unregistered tool name and input, the generic renderer shows the name and an input summary of at most 200 characters.

**Validates: Requirements 7.2, 7.14**

### Property 24: Diff layout depends only on width and preserves content

*For any* diff and *for any* width, the layout is split exactly when width ≥ 120; and re-rendering the same diff across the 120 threshold preserves the multiset of added and removed line texts.

**Validates: Requirements 7.5, 7.6**

### Property 25: Shell output truncation and expansion

*For any* output and *for any* line limit in 1 to 1,000, the collapsed view shows at most the limit lines and a hidden count equal to the total minus the shown lines (with no expand action when nothing is hidden); expanding shows all lines; collapsing again returns the original collapsed view.

**Validates: Requirements 7.7, 7.8**

### Property 26: Consecutive same-kind tool calls group correctly

*For any* sequence of rows, a group is formed exactly from maximal runs of two or more consecutive calls of the same kind among read, list, glob and grep, with the count equal to the run length and member order preserved.

**Validates: Requirements 7.13**

### Property 27: Permission and question prompts are consistent with the event history

*For any* sequence of `permission.requested`, `permission.replied`, `question.asked`, `question.replied` events and reload results: prompts are shown in arrival order; a request id appears at most once, with a reload replacing an existing entry for the same id; a `replied` event removes that id and emits no reply effect; and the pending badge for a session is present exactly when that session has at least one pending prompt.

**Validates: Requirements 8.1, 8.2, 8.4, 8.10, 8.13**

### Property 28: Empty question answers are rejected

*For any* question answer with no selected option and a free-text value that is empty or whitespace, submission is rejected, the prompt stays open and a required-answer message is produced.

**Validates: Requirements 8.9**

### Property 29: Session titles are validated after trimming

*For any* string, a rename is accepted exactly when its trimmed length is between 1 and 200 characters inclusive, and the value sent is the trimmed string.

**Validates: Requirements 9.5, 9.6**

### Property 30: Interrupt requires a busy session and a second press within 2 seconds

*For any* sequence of interrupt presses with times and busy flags, a press while idle does nothing, the first press while busy calls interrupt and sets the pending indicator, and a second press within 2 seconds of the first confirms the stop.

**Validates: Requirements 9.16, 9.17**

### Property 31: Child-session navigation follows the session tree

*For any* session tree, "next" and "previous" move through the parent followed by its children in creation order, and stay on the current session when no parent or child exists in that direction.

**Validates: Requirements 9.20**

### Property 32: Context usage and header text are bounded

*For any* used and limit values, the displayed percentage is an integer in 0 to 100, or a placeholder when the limit or usage is missing; and *for any* title and width the header title is truncated with an ellipsis only when too long and never exceeds the available width.

**Validates: Requirements 9.21, 13.1, 13.2**

### Property 33: Severity maps to the specified tokens

*For any* finding severity, critical and high map to `error`, medium to `warning`, low and informational to `info`.

**Validates: Requirements 10.9**

### Property 34: Provider login polling stops on the right condition

*For any* sequence of poll outcomes and elapsed times, polling occurs every 2 seconds and stops at the first of success, failure, user cancel, or 10 minutes, and the provider is marked connected only on success.

**Validates: Requirements 11.5, 11.6, 11.7**

### Property 35: Masked credentials reveal at most four trailing characters

*For any* credential string, the masked form consists of bullet characters plus at most the last 4 characters of the credential, and no error message, log line or Timeline text produced by the TUI contains the full credential.

**Validates: Requirements 11.12**

### Property 36: Palette search ranks matches by score

*For any* set of action names and *for any* query, every returned action matches the query by case-insensitive fuzzy matching, results are ordered by non-increasing score, and no match yields an empty-result indication with the search text kept.

**Validates: Requirements 12.1**

### Property 37: Keybinding resolution

*For any* user keybinding map: the default table has exactly one default shortcut per required action with no conflicts; an unparseable key string or unknown action yields a diagnostic and the default is kept; two actions on one key in one context yield a conflict diagnostic naming both actions and the key, and the later action keeps its default; and help lists the resolved keys, not the defaults.

**Validates: Requirements 12.2, 12.3, 12.4, 12.5, 12.6**

### Property 38: Dialogs capture keys and disabled mouse is ignored

*For any* key event while a dialog is open, no Session_View shortcut action runs; *for any* mouse event while mouse support is disabled, state is unchanged.

**Validates: Requirements 12.7, 12.11**

### Property 39: Leader sequences complete or cancel without leaking keys

*For any* second key and delay after the Leader_Key, a matching key within 2 seconds runs its action; any other key, or a delay beyond 2 seconds, cancels the sequence, and in every case the leader key and the pending key are never inserted into the Composer.

**Validates: Requirements 12.10**

### Property 40: Reconnect backoff doubles to a 30-second cap and resets

*For any* number of consecutive failures n ≥ 0, the delay is `min(2^n seconds, 30 seconds)`, and after a successful connection the next delay is 1 second.

**Validates: Requirements 13.3, 13.4**

### Property 41: Reconnect carries the last received event id

*For any* sequence of events with ids followed by a disconnect, the reconnect request carries the id of the last event that had one, and carries none if no event had an id.

**Validates: Requirements 13.5**

### Property 42: Toasts are bounded and error toasts survive

*For any* sequence of toast pushes, dismissals and clock advances, at most 3 toasts are visible; when a push exceeds 3 the oldest non-error toast is dropped; non-error toasts expire 5 seconds after appearing; error toasts are removed only by dismissal; and the text of a toast from `session.error` is at most 200 characters.

**Validates: Requirements 13.7, 13.8**

### Property 43: Notifications fire only while the terminal is unfocused

*For any* interleaving of focus changes and qualifying events with notifications enabled, exactly one notification is emitted per qualifying event that occurs while unfocused and none while focused.

**Validates: Requirements 13.10**

### Property 44: Layout is a pure function of size, with a size gate

*For any* terminal size sequence, below 60×16 only the size warning (current size and the minimum) is shown and Composer text, cursor and timeline anchor are unchanged; at or above 60×16 all views and dialogs have non-overlapping rectangles within bounds with the Composer fully visible; the sidebar default is hidden exactly when width < 100; and returning to a valid size restores the previous view.

**Validates: Requirements 14.2, 14.7, 14.9, 14.10, 10.3**

### Property 45: No rendered line exceeds the terminal width

*For any* string with ASCII, East Asian wide, emoji and combining characters and *for any* width ≥ 1, `Truncate` and `Wrap` output lines have display width at most the width, with wide characters and emoji counted as 2 cells and combining characters as 0.

**Validates: Requirements 14.6**

### Property 46: Preference precedence and validity

*For any* combination of environment value, config value and default for each preference key, the effective value is the first valid one in that order; invalid values produce a warning naming the key; unknown keys in the section produce exactly one warning each and do not affect other keys.

**Validates: Requirements 15.2, 15.3, 15.4, 15.7**

### Property 47: Preferences round-trip

*For any* valid `tui` configuration object, serializing, parsing, and serializing again yields an equivalent object.

**Validates: Requirements 15.6**

### Property 48: Parity check reports exactly the failing rows

*For any* matrix, the checker exits 0 exactly when every row has a unique id, a mapping that resolves (requirement numbers exist, test names exist) or an exclusion of 20 to 500 characters, and otherwise exits non-zero and prints each failing row id with the rule it broke.

**Validates: Requirements 16.1, 16.2, 16.3, 16.4, 16.5**

### Property 49: Timeline row types and destinations match the Web_App fixtures

*For any* fixture session, the sequence of Timeline row types produced by the TUI equals the web fixture, and the TUI navigation destination list equals the web destinations in order.

**Validates: Requirements 16.7, 10.1**

### Property 50: Redraw rate is capped at 60 per second

*For any* burst of state changes within a one-second window, the number of frames written is at most 60.

**Validates: Requirements 17.3**

### Property 51: The forbidden-term scanner detects every variant

*For any* prefix of 0 to 64 characters, *for any* variant of the term (no separator, or one or more spaces, hyphens or underscores, in any letter case) and *for any* suffix of 0 to 64 characters, a scope file containing the concatenation produces a match at the correct line.

**Validates: Requirements 18.10, 18.2**

### Property 52: The forbidden-term scanner has no false positives

*For any* file in scope that contains no variant of the term, including near misses with other separators or partial words, the scanner reports no match.

**Validates: Requirements 18.11**

### Property 53: Scanner exit status follows the result

*For any* scan outcome, the exit status is 1 if at least one match was found, otherwise 2 if at least one target could not be read, otherwise 0, and every unreadable target is reported with its name and reason while scanning continues.

**Validates: Requirements 18.4, 18.5, 18.12**

## Error Handling

| Condition | Handling | Requirement |
|---|---|---|
| Core unreachable at start, or no response in 10 s | Print address and error to stderr on the normal screen, exit non-zero, stop any embedded Core | 1.9 |
| 401 from Core | Exit non-zero with "authentication failed"; credential never printed | 1.11, 11.12 |
| Unknown `--session`, `--model`, `--agent` | Exit with id in message (session); notice and keep selection (model, agent) | 1.13, 1.14 |
| stdin or stdout not a terminal | No control sequences, stderr message, non-zero exit | 14.5 |
| Panic or fatal internal error | Restore terminal, write message and stack to a log file under the data directory, print its path to stderr, exit non-zero; log write failure prints to stderr | 14.4 |
| SIGINT, SIGTERM, hang-up, console close | Restore terminal within 500 ms, stop embedded Core, exit non-zero | 14.3, 1.2 |
| SSE disconnect | `Reconnecting` indicator, backoff 1 s to 30 s, `Last-Event-ID` on reconnect; `server.resync` triggers reload | 13.3–13.6 |
| Reload failure | Keep prior Timeline, error notice, 3 retries at 2 s | 4.14 |
| Request failure in a view or panel | Error message naming the destination, retry action, keep existing data | 10.11, 3.4 |
| Rejected prompt, upload, permission reply, question reply | Keep input or prompt, show the Core reason | 5.16, 5.17, 8.3 |
| Config write failure or 10 s timeout | Keep previous value, "not saved" notice | 2.6, 15.8 |
| Invalid theme file | Keep previous theme, error naming the file | 2.11 |
| Invalid keybinding or conflict | Startup diagnostics, ignore entry, keep default, start normally | 12.4, 12.5 |
| Clipboard unavailable | Error toast within 1 s, selection kept | 12.12 |
| Data directory unreadable or unwritable | In-memory state, one notice | 15.9 |
| Terminal smaller than 60×16 | Size warning, state retained | 14.9 |
| Export failure | Error message, no partial file (write to a temp file in the target directory, rename on success) | 9.19 |
| Unknown tool or part type | Generic row, rendering continues | 7.2, 4.15 |
| Unknown event type or unknown JSON field | Ignored by the reducer and decoder | 4, 13 |

Errors shown to the user pass through one `redact` function that removes credentials and replaces them with `Mask` output. A panic inside a single row renderer is recovered and rendered as an error row for that row only, so one bad part cannot take down the Timeline. This recovery is distinct from the fatal path in `term.Guard`.

## Testing Strategy

### Dual approach

Unit and example tests cover specific scenarios, error paths and integration points. Property tests cover the 53 properties above. Property tests use **`pgregory.net/rapid`** (already in `go.mod`); no property-testing code is written from scratch. Each property is one rapid test, run with at least 100 iterations (`-rapid.checks=100` default is raised in the shared test helper), and carries a tag comment in this format:

```go
// Feature: bellu-code-tui, Property 14: Resync converges to a fresh load
func TestProperty14ResyncConverges(t *testing.T) { rapid.Check(t, func(t *rapid.T) { ... }) }
```

Property 14 and Property 5 run at least 100 generated cases per run, as Requirements 19.5 and 19.6 demand.

### Test layers

1. **Pure unit and property tests**: `store`, `theme`, `render`, `timeline`, `timeline/tools`, `composer`, `keys`, `prefs`, `check/forbidden`, `check/parity`. These need no terminal and no network.
2. **Component tests with a fake client**: `views` and `dialogs` against an in-memory `api.Client` interface and fake clock. They assert state and emitted effects, which covers the EXAMPLE criteria (Requirements 1, 3.3–3.4, 3.6–3.8, 5.3, 5.7, 5.9–5.10, 5.12, 5.16–5.18, 6.6, 6.11–6.13, 6.15, 8.3, 8.5–8.8, 8.11–8.12, 9.3–9.4, 9.7–9.15, 9.18–9.19, 10.5–10.8, 10.10–10.12, 11, 13.9, 13.11–13.13, 15.1, 15.5, 15.8–15.9).
3. **Golden-frame tests** (`termtest`): render Home, Session with each row type (user message, assistant text, reasoning block, tool call, diff, session error row), and every Dialog at 80×24 and 120×40, with a fixed theme, truecolor depth and fixed timestamps, and compare text and cell styles with `testdata/tui/golden/*.frame`. On mismatch the test fails with test name, size, and row and column of the first differing cell (19.2, 19.3). The comparer itself has a test with a seeded one-cell difference. Goldens also cover each tool renderer in pending, running, completed and failed states (19.1), and the `primary`, `diffAdd`, `diffDelete` and `syntax-*` token use (2.2, 2.12). Update with `go test ./internal/tui/... -update`.
4. **Integration tests**:
   - Fake-provider Core on a free port (reusing `internal/core` test helpers from `cmd/bellu`'s test package, since `internal/tui` may not import core): drive the TUI through a prompt, a tool call, a permission request and a question; assert the frame after each step; 60 s timeout that names the step that did not finish (19.4).
   - PTY tests with `creack/pty`: alternate-screen enter and restore on normal quit, SIGINT, SIGTERM, SIGHUP and panic (14.1, 14.3, 14.4); non-tty exit (14.5); resize (14.2); embedded Core lifecycle (1.2); connect timeout (1.9).
   - Windows: the same lifecycle tests run in a Windows CI job using ConPTY (14.8).
   - Terminal panel against a fake WebSocket endpoint (10.7).
5. **Fixture parity tests**: the web-side script writes `internal/tui/fixtures/*.json` (theme-resolved, tool labels, row types, navigation destinations, settings pages, tool registry keys, highlighted languages). CI regenerates them and fails on a diff, so a Web_App change that is not mirrored fails the TUI tests (2.14, 7.1, 7.14, 10.1, 11.1, 16.7).
6. **Performance tests** (INTEGRATION classification, so benchmarks with thresholds rather than properties): first frame ≤ 500 ms p95 over 20 runs (17.1); open 1,000-message session ≤ 1 s p95 (17.2); idle CPU < 2% over 60 s with heartbeats only (17.4); resident memory < 300 MB with a 5,000-message session after a full scroll (17.5); scroll and typing ≤ 100 ms on 5,000 messages (17.6); 50 ms row update on 500 rows (4.13); loading indicator after 1 s with input still accepted (17.7). These run in a nightly job and in CI on the reference machine class, with thresholds from the requirements.
7. **Architecture, format and lint**: the new `internal/archtest` rule (19.8) has a fixture package that imports a forbidden core package and expects a failure that prints both paths. `gofmt`, the repository lint command and `internal/archtest` run on the TUI source (19.7).
8. **Forbidden-term and parity checks as CI gates**: `tuicheck forbidden --mode=full` and `tuicheck parity` run on every change that touches the TUI scope, and merging is blocked on failure (18.7, 19.9). Fast mode runs as a pre-commit-equivalent job. Timing (18.13) is verified on a generated 5,000-file, 100 MB tree. A test asserts the CI workflow file contains both steps and marks the job required.

### Why property testing applies here, and where it does not

The TUI is mostly pure transformations (reducer, row building, theme resolution, quantization, filtering, truncation, parsing, key resolution, validation), which suit property tests. It does not apply to: terminal lifecycle and signals, process launch, PTY behavior, performance thresholds, clipboard and external-editor integration, and visual rendering. Those use integration tests, benchmarks and golden frames as listed above.

### Requirement coverage map

| Requirement | Properties | Other test layers |
|---|---|---|
| 1 | 1 | Component, PTY, integration |
| 2 | 2–7 | Golden, fixture parity |
| 3 | 8 | Component, golden |
| 4 | 9–14 | Golden, benchmark |
| 5 | 15–19 | Component |
| 6 | 20–22 | Component |
| 7 | 23–26 | Golden, fixture parity |
| 8 | 27, 28 | Component, golden |
| 9 | 29–32 | Component |
| 10 | 17, 33, 44, 49 | Component, PTY |
| 11 | 34, 35 | Component |
| 12 | 17, 36–39 | Component |
| 13 | 14, 40–43 | Component, SSE httptest |
| 14 | 44, 45 | PTY, Windows CI |
| 15 | 46, 47 | Component |
| 16 | 48, 49 | Fixture parity |
| 17 | 50 | Benchmarks |
| 18 | 51–53 | Temp-tree tests, full-mode job |
| 19 | 5, 14 | Golden, integration, archtest, CI |
| 22 | 82–101 | Component, golden, fake-Core, PTY |

### Open items to confirm during implementation

- The exact shape of delta fields in `message.part.updated` and the paging parameters of the message list endpoint come from `api/openapi.json` and `internal/core/event/types.go`; the reducer and loader adapt to them without changing the design.
- The alpha compositing rule for 8-digit hex theme values is verified by the theme parity fixture (Property 3), which is the oracle.
- The Web_App shortcut chords (home, sidebar, search) are read from `shortcuts.ts` when the key table is written, and any chord a terminal cannot express maps to the leader sequences listed above.

## Extended parity (Requirement 20)

Requirement 20 adds reference TUI capabilities that earlier requirements left out. All of it stays inside the existing package layout; no new top-level package is added.

### Package placement

| Capability (criteria) | Package | Notes |
|---|---|---|
| New actions, default bindings, `find.*`, `session.user.next/prev`, `session.line.up/down`, `model.favorite.next/prev`, `tab.1`..`tab.9`, `tab.next/prev/close/reopen`, `stash.*`, `prompt.fullscreen` (20.1, 20.6, 20.8, 20.11, 20.27, 20.36, 20.38 to 20.40) | `internal/tui/keys` | Added to the `Action` registry so palette and help list them. `tab.N` bindings are `<leader> N`. |
| Which-key panel data (20.20, 20.21) | `internal/tui/keys` and `internal/tui/views` | `Leader.Pending()` returns the completions from the resolved bindings; `views` renders the overlay. |
| Redo, selection, buffer start/end, delete word forward, kill to line start (20.22 to 20.26) | `internal/tui/composer` | Uses the existing undo ring and kill ring. |
| Stash storage (20.29, 20.31, 20.32) | `internal/tui/statefiles` and `internal/tui/composer` | `stash.json` next to the history file, capped at 50, written atomically. |
| Find bar, match highlighting, user-message navigation, line scroll, thinking mode, permission fullscreen, copy id and transcript (20.1 to 20.4, 20.6 to 20.10, 20.19, 20.27, 20.28) | `internal/tui/views` (session) with pure helpers in `internal/tui/timeline` | `timeline.FindMatches(rows, query)` and `timeline.UserAnchors(rows)` are pure; `store` keeps `Find{Query, Cur}` and `ThinkingMode`. |
| Jump, subagent, stash, error details, image preview dialogs; model-dialog provider shortcut; palette entries for provider connect and MCP list (20.5, 20.15 to 20.18, 20.30, 20.33, 20.34, 20.53, 20.54) | `internal/tui/views/dialogs` | Image decode and `HalfBlock(img, w, h)` live in `render`. |
| Session tabs, title updates, suspend, open documentation, favorite cycling, light/dark toggle, missing directory screen, tab strip (20.11 to 20.14, 20.35 to 20.45, 20.52) | `internal/tui/app` (routing) and `internal/tui/term` (title, suspend, browser) | `app` owns `Tabs{Items, Active, Closed}`; `term.SetTitle`, `term.Suspend`. |
| Short flags, positional directory, `--print-logs`, resume line (20.46 to 20.51) | `cmd/bellu/tui.go` | Flag aliases are registered on the same flag set, so Requirement 1 validation is shared. The resume line is printed after `term` restores the terminal. |
| Exclusions (20.55) | `internal/tui/parity/matrix.json` | Rows LCH-010 and CMD-012 keep their exclusion text. |

### Design decisions

- **Find** is computed on row plain text after wrapping at the current width, so highlights follow resize. Matches are `(row, startCell, endCell)` triples in document order; the current index wraps modulo the count.
- **Thinking_Mode** replaces the existing boolean in `store`. `hidden` removes reasoning rows in `BuildRows`, not in the renderer, so scroll offsets stay consistent. A stored boolean in preferences maps to `shown` or `collapsed`.
- **Tabs** are an ordered list of session ids with an active index. Slot `n` maps to index `n-1`. Closing pushes the id to a closed stack of at most 10 entries.
- **Stash** entries hold text plus attachment references. Push and pop are the only operations that change order; delete removes one entry.
- **Image preview** decodes with the standard `image` packages, scales with nearest neighbor to `w` cells by `2h` pixels, and emits one `▀` per cell. Terminal graphics are used only when the capability probe from `term` reports support.
- **Resume line** is printed by `cmd/bellu` after `Program.Run` returns, so it never appears inside the alternate screen.

### Correctness Properties

### Property 54: Find matches are complete, ordered and wrap

*For any* list of Timeline rows and any non-empty query, `FindMatches` returns every case-insensitive occurrence in document order, each match lies within one row, and advancing the current match N times, where N is the match count, returns to the starting match; for an empty result the scroll offset is unchanged.

**Validates: Requirements 20.1, 20.2, 20.3**

### Property 55: User-message navigation lands on user messages

*For any* Timeline and any first visible row, next-user-message selects the first user message after that row and previous-user-message selects the last one before it; when none exists the offset is unchanged.

**Validates: Requirements 20.6, 20.7**

### Property 56: Line scroll moves one row and stays clamped

*For any* Timeline height, viewport height and offset, a line-down or line-up scroll changes the offset by exactly one row, except at the limits, where the offset is unchanged.

**Validates: Requirements 20.8**

### Property 57: Thinking_Mode cycles through three states

*For any* Timeline that contains reasoning blocks, three toggles return to the starting mode, and in `hidden` mode `BuildRows` returns no reasoning row while every other row keeps its order.

**Validates: Requirements 20.19**

### Property 58: Tab slot mapping and closing

*For any* list of 1 to 20 Session_Tabs and any digit from 1 to 9, activating the digit selects the tab at index `digit-1` when it exists and otherwise leaves the active tab unchanged; closing the active tab never leaves the active index out of range; closing then reopening restores the closed session id.

**Validates: Requirements 20.36, 20.37, 20.39, 20.40**

### Property 59: Stash round trip and bound

*For any* sequence of push, pop and delete operations, popping after a push of a draft returns that draft's text and attachments, the Stash never holds more than 50 entries, entries stay newest first, and serializing then parsing the Stash file yields an equal Stash.

**Validates: Requirements 20.29, 20.30, 20.31, 20.32**

### Property 60: Short flags equal long flags

*For any* combination of `-c`, `-s`, `-p` and their long forms with generated values, parsing yields the same launch options and the same validation errors for the short and the long spelling.

**Validates: Requirements 20.48**

### Property 61: Half-block preview fits its box

*For any* image of positive size and any box of `w` by `h` cells, `HalfBlock` returns exactly the number of rows needed for the scaled image, at most `h`, and no row wider than `w` cells, with the aspect ratio preserved within one pixel.

**Validates: Requirements 20.53**

### Error handling and testing additions

- Failures to save mode, title or stash show an error toast and keep the in-memory state (20.14); a missing working directory shows the screen of 20.52 instead of a fatal error.
- Properties 54 to 61 are implemented with `pgregory.net/rapid` at 100 or more iterations, each tagged `Feature: bellu-code-tui, Property N`. Dialogs, the tab strip, the which-key panel and the missing directory screen get golden frames at 80x24 and 120x40. Suspend and title behavior are covered by the PTY tests of task 18.3.

## Closing partial parity (Requirement 21)

Requirement 21 closes the 52 Parity_Matrix rows that were `partial`. No new top-level package is added and the Core gets no new endpoint: every Core call below uses an operation in `api/openapi.json` or a route already allowlisted in `internal/tui/api/openapi_coverage_test.go`. The reference TUI source (read only) was used to fix the exact behavior of each missing piece: tab history and unread cycling, the diff viewer keymap and review marks, the terminal pane and its job tabs, the variant dialog, the fork, shell-output, update and worktree-name dialogs, the crash screen with copy, restart and quit actions, the startup loading overlay (shown after 500 ms and held at least 3 s there, 1 s here), the theme error toast, the scroll acceleration setting, the `none` binding value and the attention sounds. Colors, names and assets are Bellu's: every element uses Bellu_Theme tokens with `primary` `#FF4A23`, and the sound files are made for Bellu Code.

### Concurrency rule and extension points

The sub-tasks of task group 22 run in parallel, so each owns whole files and no two share one. Shared tables become registries so a group adds a file instead of editing a common one. Task 22.1 creates the registries and wires them once; every later sub-task only adds files.

| Registry | File | Used by |
|---|---|---|
| `prefs.RegisterExt(Key{...})` for new `tui.*` keys, with typed getters `Bool`, `Int`, `Float`, `String` and the same env, file and round-trip rules as Requirement 15 | `internal/tui/prefs/ext.go` | every group that adds a preference |
| `keys.RegisterGroup(name, []Action)` with default bindings, palette titles and which-key data | `internal/tui/keys/ext.go` | every group that adds an action |
| `app.RegisterHandlers(map[keys.ActionID]Handler)` and `app.RegisterMsgHandler(...)` | `internal/tui/app/registry.go`, hooked once in `model.go` | every group that adds a handler |
| `store.RegisterReducer(func(State, wire.Event) State)` run after the base reducer | `internal/tui/store/ext.go` | unread marks, pending counts, pins, queue |
| `dialogs.Register(kind, factory)` and `panels.Register(kind, factory)` | `internal/tui/views/dialogs/registry.go`, `internal/tui/views/panels/registry.go` | new dialogs and panels |
| `routes.Register(id, factory)` for Route_Screens | `internal/tui/views/routes/registry.go` | Stats, Diff_Viewer, gallery, not found |
| Layout slots: `app.AddStrip(pos, fn)`, `app.AddOverlay(fn)`, `app.AddHitRegion(fn)` | `internal/tui/app/layout_slots.go`, hooked once in `layout.go` | tab strip position, toast click, pane focus |
| `session.AddSidebarSection(name, fn)` | `internal/tui/views/session/sidebar_registry.go` | projects and MCP sections |

### Package placement

| Group and rows | Criteria | Package and files | Core data |
|---|---|---|---|
| Tabs and navigation: RTE-003, RTE-004, CMD-007 | 21.1 to 21.12 | `internal/tui/app` (`tabs_unread.go`, `tabs_history.go`, `tabstrip_pos.go`, `handlers_tabs.go`), `internal/tui/views/routes` (`stats.go`, `notfound.go`, `gallery.go`), `keys/ext_tabs.go`, `prefs/ext_tabs.go`, `store/ext_tabs.go`, `api/stats_ext.go` | `GET /api/session/{id}/stats`; Unread_Mark from `session.idle` and `session.error` events |
| Terminal panel and job tabs: SBP-009, SBP-010, WSS-014, KEY-015 | 21.17 to 21.30 | `internal/tui/views/panels` (`screen_sgr.go`, `screen_alt.go`, `scrollback.go`, `terminal_tabs.go`, `jobs.go`), `keys/ext_terminal.go`, `api/shell_ext.go` | terminal WebSocket (one per Terminal_Tab); shell list and `POST /api/shell/{id}/kill` |
| Diff viewer: SBP-008, KEY-014 | 21.31 to 21.40 | `internal/tui/views/panels` (`diffviewer.go`, `difftree.go`), `internal/tui/timeline` (`diffnav.go`, pure hunk and file functions, review marks), `keys/ext_diff.go` | `GET /api/session/{id}/diff` with optional `message_id` |
| Composer and prompt: KEY-016, PRM-008, PRM-016, CMD-030 (paste summary, file context) | 21.41 to 21.50, 21.58, 21.59 | `internal/tui/composer` (`clear.go`, `pending_attach.go`), `internal/tui/views/composerui` (`footer.go`), `internal/tui/term` (`clipimage.go`), `keys/ext_composer.go`, `prefs/ext_composer.go` | `POST /api/session/{id}/upload`; inbox delivery `queue` |
| Dialogs: DLG-006, DLG-015, DLG-016, DLG-018, DLG-019, DLG-021, DLG-023, CMD-005, CMD-014 | 21.13 to 21.15, 21.51 to 21.53, 21.60 to 21.79 | `internal/tui/views/dialogs` (`open.go`, `variant.go`, `pins.go`, `mcptoggle.go`, `skillpicker.go`, `fork.go`, `shelloutput.go`, `exportoptions.go`, `exportfmt.go`, `workspaces.go`, `worktreename.go`, `slug.go`), `internal/tui/statefiles/pins.go`, `api/mcp_ext.go`, `api/worktree_ext.go` | `POST /api/mcp/{name}/connect`, `.../disconnect`, `POST /api/session/{id}/skill`, `POST /api/session/{id}/fork`, `GET /api/shell/{id}/output`, `GET /api/session/{id}/export`, `GET/POST /api/worktree`, `POST /api/worktree/remove`, `PATCH /api/session/{id}/directory`. Pins stay in the TUI because `SessionInfo` has no pin field. |
| Timeline: TLN-018, TLN-023, TLN-025, WSS-007, CMD-043 | 21.80 to 21.89 | `internal/tui/timeline` (`anchors.go`, `source.go`), `internal/tui/timeline/tools` (todo and subagent label changes), `internal/tui/views/session` (`goto_anchor.go`, `thinking_style.go`), `keys/ext_timeline.go`, `prefs/ext_timeline.go` | none |
| Mouse and keys: KEY-022, KEY-025, KEY-005, KEY-004, HFS-005 | 21.90 to 21.101 | `internal/tui/render` (`selection.go`), `internal/tui/keys` (`binding_disable.go`, `wheel.go`, `reference_actions.go`), `internal/tui/parity/reference_actions.json`, `internal/tui/app` (`mouse_select.go`, `mouse_focus.go`, `mouse_toast.go`), `prefs/ext_mouse.go` | none |
| Theme and screens: THM-007, THM-009, RTE-005, RTE-007, RTE-013, CMD-019, CMD-021, CMD-030 (animations, diff wrap) | 21.102 to 21.124 | `internal/tui/theme` (`terminalpalette.go`, `modelock.go`), `internal/tui/term` (`palette_query.go`), `internal/tui/views/screens` (`splash.go`, `crash.go`, `diagnostics.go`, `update.go`), `internal/tui/app` (`startup.go`, `recover.go`, `reload.go`, `handlers_screens.go`), `prefs/ext_screens.go` | `GET /api/config`, `GET /api/info`; `bellu update` as a child process |
| Web pages: WNV-002, WNV-004, WNV-007, WNV-008, WNV-009, WNV-010, WNV-014, WST-001 | 21.125 to 21.151 | `internal/tui/views/pages` (`findings_status.go`, `findings_filter.go`, `bom_tabs.go`, `scanners_actions.go`, `customize_tabs.go`, `settings_general.go`), `internal/tui/views/home/setup.go`, `internal/tui/views/session/sidebar_projects.go`, `internal/tui/api` (`pages_ext.go`, `setup_ext.go`, `skillfile_ext.go`), allowlist in `openapi_coverage_test.go` | `POST /api/experimental/findings/{id}/status`, `/api/experimental/bom/ai`, `/cloud`, `POST /api/experimental/scans`, `/{id}/cancel`, `/{id}/events`, `PUT .../projects/{id}/auto-scan`, `POST` and `DELETE .../roots`, `GET /api/setup/status`, `GET /api/plugin`, `POST /api/mcp/{name}/auth`, `GET/PUT /api/skill/{name}/file`, `PATCH /api/config` |
| Launch and notifications: LCH-016, PRQ-009, PRQ-007, SBP-003, CMD-049 | 21.16, 21.54 to 21.57, 21.152 to 21.161 | `cmd/bellu/tui_exit.go`, `internal/tui/term` (`attention_sound.go`, `sounds/*.wav`), `internal/tui/views/panels/queue_manage.go`, `internal/tui/views/session/sidebar_mcp.go`, `internal/tui/app/badges.go`, `prefs/ext_attention.go`, `api/inbox_ext.go` | `PATCH` and `DELETE /api/session/{id}/inbox/{item_id}`; `GET /api/mcp` |

### Design decisions

- **Terminal_Screen.** The screen model in `views/panels` becomes a cell grid with attributes, a main buffer, an alternate buffer and a scrollback ring of 2000 lines. The parser handles CSI `m` (SGR), cursor moves (`A B C D H f G d`), erase (`J K X`), insert and delete (`L M @ P`), scroll regions (`r`), save and restore cursor, and the private modes `?1049`, `?25` and `?7`. The 16 standard colors map to Bellu_Theme tokens: 0 `surface-base`, 1 `error`, 2 `success`, 3 `warning`, 4 `info`, 5 `syntax-keyword`, 6 `syntax-string`, 7 `text-base`, 8 `text-weak`, 9 to 14 the colors 1 to 6 mixed 25 percent toward `text-strong`, 15 `text-strong`. The default foreground is `text-base`, the default background `surface-base`, the cursor block uses `primary`. The 256-color cube and ramp use the xterm formula and 24-bit values pass through, both reduced by the existing Color_Depth downgrade.
- **Terminal_Tabs.** Each tab owns one WebSocket to `GET /api/session/{id}/terminal`. A hidden tab stays connected and keeps its screen, so toggling the panel never ends a shell. Closing a tab closes its socket, which ends the shell (the Core ends the shell when the socket closes). The panel has a tab row `Terminals | Shells | Subagents`; `Shells` lists the Core shell inventory and `Subagents` lists child sessions.
- **Diff_Viewer.** The viewer is a Route_Screen registered as `diff`. `timeline.Hunks(diff)` returns hunk start lines and `timeline.NextHunk(pos, hunks, dir)` returns the next start or the unchanged position. Review_Marks are a `map[key]hash` held in memory, with key `(session, source, path)` and the SHA-256 of the file's diff text as value, so a changed diff drops the mark by comparison on read.
- **Tabs.** `Tabs` gains `Unread map[id]kind` and `History{Entries, Pos}`. Unread kinds are set by the reducer on `session.idle` and `session.error` when the session is not active, and cleared on activation. The strip position is a layout slot (`top`, `bottom`, `side`).
- **Pins** are `[]string` in `pins.json` (atomic write, as the Stash), pruned against the loaded session list on read. Order is the order of pinning.
- **Variant cycle.** `NextVariant(levels, current)` returns the level after `current` in the list `[default] + levels`, wrapping. The same function feeds the key, the dialog and the footer.
- **Export.** `ExportRender(export, opts)` is pure and returns bytes: markdown or JSON, with thinking, tool details and timestamps included only when their option is on. The dialog remembers the last options in `tui.export` preferences.
- **Worktree name.** `Slug(s)` lowercases, replaces each run of characters outside `a-z0-9` with one hyphen, trims hyphens, and `Slug` of a result that is empty is replaced by a generated two-word name.
- **Anchors.** `timeline.RowAnchor(row)` returns `<message id>/<part id>`; `timeline.ScrollToAnchor(rows, anchor, height)` returns the offset that makes the row first visible, expanding the group that holds it, or the unchanged offset when absent.
- **Markdown source.** `tui.markdown_source` selects `render.Plain` over `render.Markdown` for text and reasoning parts; wrapping stays the same so scroll math is unchanged.
- **Selection.** The Timeline records row text and gutter widths per frame. `render.SelectionText(grid, from, to)` joins the selected cells row by row, skipping gutter and border cells and trimming trailing spaces.
- **Wheel steps.** `WheelStep(prev time, now time, count int, speed int, accel bool)` returns the row count: `speed` when `accel` is off, otherwise `min(n, 3*speed)` for the n-th event of a burst, where a burst continues while events are less than 150 ms apart.
- **Binding forms.** `ParseBinding(v any)` accepts a string, a list of strings, `false`, `"none"`, an empty list, and an object `{key, event}`. Disabling forms return the empty list, which `Resolve` already treats as unbound. `event: "release"` returns a typed error that startup reports and skips.
- **Reference action registry.** `parity/reference_actions.json` lists the 252 reference action names (the 253 names of the reference keybinding configuration without `leader`; the three names that carry the reference product name are stored as `product.settings`, `product.status` and `product.debug`). `keys.Known` accepts every name. A name that is a Bellu action id is that action; a name in the alias table (`keys.ReferenceAlias`) binds the Bellu action it stands for; every other name is `keys.Unavailable`: it is not in `keys.Registry`, so the palette and help never list it, a binding for it is added by `Resolve`, and the root answers it with the info toast `Not available in Bellu Code: <action>`. `keys.RegisteredReferenceCount` feeds the parity report and check.
- **Terminal-palette theme.** `theme.FromTerminal(palette [16]RGB, fg, bg RGB)` derives the tokens as in 21.103, keeps `primary` fixed, checks contrast of `text-base` and `text-strong` against `surface-base` with the WCAG formula, and returns `ok=false` when below 4.5 so the caller uses the Bellu palette for the detected mode. The OSC 4, 10 and 11 queries run in `term` with a 200 ms deadline.
- **Mode lock.** `theme.ResolveMode(pref, detected)` returns `pref` when it is `light` or `dark` and `detected` for `auto`.
- **Error_Screen.** `app.Recover` wraps `Update` and `View`; on panic it swaps the model for `screens.Crash` that draws with a fixed palette struct (not the theme state, which may be the cause). `Restart` rebuilds the model through the same constructor as `bellu tui`.
- **Startup_Splash.** A timer message fires 500 ms after start; if no first-data message arrived, the splash shows and records its start time; the first-data message hides it once 1 s has passed.
- **Update.** `screens.Update` runs `os.Executable() update` with `exec.CommandContext`, streams stdout and stderr lines as messages and ends in `installed` or `failed`. The latest version is the one the update banner already holds.
- **Attention.** `AttentionDecision(kind, focused, when, soundPref)` returns `{notify, sound, bell}`. Sound files are small WAV tones generated for Bellu Code and embedded with `go:embed`; playback uses `afplay`, `paplay`, `aplay` or PowerShell and falls back to the bell when the player is missing or fails.
- **Findings and BOM.** `FilterFindings(rows, filters)` applies the client-side filters and `GroupFindings(rows, by)` partitions rows; both are pure. Paging keeps the cursor from the last response and appends the next page. AI-BOM and Cloud-BOM load from `/api/experimental/bom/ai` and `/cloud` on first view of the tab; the two routes join the experimental allowlist.
- **Setup count.** `SetupProgress(steps)` returns the number of true values among provider, intel and project; the Home_View shows the Core `done` value and the test asserts both agree.

### Correctness Properties

### Property 62: Unread navigation and Tab_History stay valid

*For any* list of Session_Tabs with Unread_Marks and any active index, next-unread and previous-unread select a tab that has a mark, wrap at the ends and leave the active tab unchanged when no mark exists; and *for any* sequence of tab activations, back and forward commands, the Tab_History never holds more than 50 entries, holds no two equal adjacent entries, and back followed by forward returns to the starting entry.

**Validates: Requirements 21.6, 21.8, 21.9, 21.10**

### Property 63: Terminal_Screen applies attributes and keeps its bounds

*For any* byte stream of printable text and SGR sequences, every written cell carries the colors and attributes in force when it was written, the scrollback never exceeds 2000 lines and keeps the newest lines, and entering then leaving the alternate screen restores the main grid and scrollback unchanged.

**Validates: Requirements 21.17, 21.18, 21.20**

### Property 64: Diff hunk and file navigation lands on starts

*For any* diff with at least one hunk and any position, next-hunk selects the first hunk start after the position and previous-hunk the last start before it, and when none exists the position is unchanged; next-file and previous-file move the selection by one file and are unchanged at the ends.

**Validates: Requirements 21.33, 21.34**

### Property 65: Review marks toggle and invalidate

*For any* set of files and any sequence of mark toggles, toggling a file twice restores its mark, the displayed count equals the number of marked files, and a file whose diff text changed has no mark.

**Validates: Requirements 21.38, 21.39**

### Property 66: Clear then undo restores the Composer text

*For any* Composer text, clearing empties the text and chips, and the undo key then restores the original text.

**Validates: Requirements 21.41**

### Property 67: Variant cycling returns to the start and stays supported

*For any* list of supported levels and any current selection, pressing the cycle key `len(levels)+1` times returns to the current selection, every intermediate selection is `default` or a supported level, and a model with no levels leaves the selection unchanged.

**Validates: Requirements 21.51, 21.52, 21.53**

### Property 68: Queue reorder and cancel keep the other items

*For any* queue and any item, move-up or move-down swaps the item with its neighbour and leaves every other item in place, at the first or last position it changes nothing and sends no request, and cancel removes exactly that item and keeps the order of the others.

**Validates: Requirements 21.55, 21.56**

### Property 69: Pins round trip and order

*For any* sequence of pin and unpin operations on a set of sessions, pinning then unpinning a session restores the earlier list, pinned sessions are listed first in pinning order, ids missing from the session list are dropped, and serializing then parsing `pins.json` yields an equal list.

**Validates: Requirements 21.60, 21.61**

### Property 70: Shell output window is a bounded suffix

*For any* sequence of output pages, the displayed text is a suffix of the concatenated output, is at most 64 KiB, splits no character, and the omitted notice is shown exactly when text was dropped.

**Validates: Requirements 21.70, 21.71**

### Property 71: Export content follows the options

*For any* session export and any options, the rendered file contains reasoning text only when include thinking is on, tool input and output only when include tool details is on, timestamps only when include timestamps is on, and the JSON format parses back to the session messages.

**Validates: Requirements 21.73, 21.74**

### Property 72: Worktree names are slugs

*For any* string, `Slug` returns only the characters `a-z`, `0-9` and `-` with no leading or trailing hyphen and no two hyphens in a row, applying it twice equals applying it once, and the name sent to the Core is never empty.

**Validates: Requirements 21.77**

### Property 73: Going to an Anchor shows it first

*For any* Timeline rows and any Anchor in them, going to the Anchor makes that row the first visible row, within the scroll limits, and *for any* Anchor not in the rows the offset is unchanged; jump-to-last-user-message selects the last user row or leaves the offset unchanged when there is none.

**Validates: Requirements 21.81, 21.83**

### Property 74: Markdown source mode shows the source

*For any* message text, with `tui.markdown_source` on the displayed lines joined equal the source text modulo wrapping, and toggling the setting twice returns the original display.

**Validates: Requirements 21.85, 21.86**

### Property 75: Selected text excludes decoration

*For any* frame of rows with gutters and any selection rectangle, the copied text equals the row texts inside the rectangle joined by line breaks, contains no gutter or border cell, and has no trailing space on any line.

**Validates: Requirements 21.90, 21.91**

### Property 76: Wheel steps are bounded and reset

*For any* sequence of wheel event times and any speed from 1 to 20, with acceleration off every step equals the speed; with acceleration on every step is at least 1 and at most 3 times the speed, never decreases inside a burst of events less than 150 ms apart, and is 1 for the first event after a gap of 150 ms or more.

**Validates: Requirements 21.94, 21.95**

### Property 77: Disabling binding forms are equivalent

*For any* action and any of the values `"none"`, `false` and an empty list, parsing yields the same resolved bindings as the action having no key, and *for any* key string, the object form with `event` `press` resolves like the plain string.

**Validates: Requirements 21.96, 21.97**

### Property 78: The terminal-palette theme keeps the brand and the contrast

*For any* 16-color palette, foreground and background, the derived theme has `primary` equal to `#FF4A23`, and either every text token has a contrast ratio of at least 4.5 against `surface-base` or the result is reported as unusable so the Bellu palette is used.

**Validates: Requirements 21.103, 21.104**

### Property 79: Findings filters, grouping and paging are consistent

*For any* list of findings and any filters, every shown row satisfies every filter, grouping partitions the shown rows with no row lost or repeated and keeps the row order inside each group, and concatenating pages gives the same rows as one request with the same filters.

**Validates: Requirements 21.126, 21.127, 21.128**

### Property 80: Setup count equals the finished steps

*For any* combination of the three setup steps, the displayed count equals the number of finished steps, and the setup status is hidden exactly when `finished` or `dismissed` is true.

**Validates: Requirements 21.147, 21.148**

### Property 81: Attention follows kind, focus and preferences

*For any* event kind, focus state, `tui.attention.when` value and sound preference, a notification is raised exactly when the kind is enabled and the focus state matches `when`, and a sound is played only when a notification is raised and `tui.attention.sound` is true.

**Validates: Requirements 21.154, 21.155, 21.156**

### Error handling and testing additions (Requirement 21)

- Every Core call in this requirement shows the Core message in an error toast and leaves the previous state in place (21.29, 21.64, 21.69, 21.79, 21.129, 21.136, 21.146). Failures of clipboard image reads, sound players and `bellu update` have a defined fallback (21.46, 21.118, 21.157).
- A panic in view code reaches the Error_Screen (21.111); a panic in one Timeline row still becomes an error row as before.
- Properties 62 to 81 use `pgregory.net/rapid` with at least 100 iterations, each tagged `Feature: bellu-code-tui, Property N`.
- Golden frames at 80x24 and 120x40 cover the tab strip in the three positions, Stats, the Diff_Viewer, the terminal panel tabs, the Open, Fork, Skills, MCP, Export, Export result, Worktree name, Shell output and Update dialogs, the Startup_Splash, the Error_Screen, the Diagnostics_Screen, the component gallery, the customize tabs, the BOM tabs and the sidebar sections. PTY tests cover the alternate screen program, clipboard image fallback, the sound fallback and the exit version line.
- `go run ./tools/tuicheck parity --report` fails while any row of Requirement 21 is `partial` (21.162).

## Building the missing parity rows (Requirement 22)
Requirement 22 builds the `missing` Parity_Matrix rows that Bellu Code can support. The Core gets no new endpoint. The reference TUI source (read only) fixed the behavior of each piece: the turn footer and the speed formula, the notice rows, the tool-row permission state, the code-mode dialog, the scrollbar and verbosity preferences, the pane resize handle with its 300 ms double-click reset, the composer job tabs, the diff file menu, the `g g` sequence, the path menu, the frecency formula and the tab settings. Where the Core lacks data, the criterion says so and the row is either approximated on the TUI side or listed in the exclusions of Requirement 22.

### Extension points
Task group 23 reuses the registries of task 22.1 (`prefs.RegisterExt`, `keys.RegisterGroup`, `store.RegisterReducer`, `app.RegisterHandlers`, `app.RegisterMsgHandler`, `app.AddStrip`, `app.AddOverlay`, `app.AddHitRegion`, `dialogs.Register`, `panels.Register`, `routes.Register`, `session.AddSidebarSection`). Each sub-task registers from its own `init` in files that it alone owns. Four places had no registry, and task 23.1 adds them once so that the later tasks add files and do not edit shared ones.

| New hook | File | Used by |
|---|---|---|
| `timeline.RegisterPostRows(func(rows []Row, ctx RowCtx) []Row)`: a pass that runs after the base rows are built and may add, replace or remove rows | `internal/tui/timeline/postrows.go` | turn footer, notices, verbosity, compaction fold, todo filter |
| `timeline.RegisterCodeBlockRenderer(lang, fn)` and `timeline.RegisterInlineHook(fn)`, hooked once in `markdown.go` | `internal/tui/timeline/md_registry.go` | math, diagrams, links |
| `session.RegisterBodyDecorator(fn)` for columns beside the Timeline, `session.RegisterComposerRows(fn)` for rows above the Composer, and `session.SidebarWidth(env)` replacing the constant `sidebarWidth`; `Render` and `Panes` both read them | `internal/tui/views/session/body_registry.go` | scrollbar, job tabs, pane resize, sidebar footer |
| `statefiles.Named(name)` with typed `Load(v)` and `Save(v)` that reuse `writeAtomic` and the in-memory fallback | `internal/tui/statefiles/named.go` | layout, frecency |

Task 23.1 also adds the pieces that several tasks share: `term.OpenPath` (the platform opener without the http check of `OpenURL`), the Path_Menu Dialog, `session.RegisterSidebarFooter(fn)` (rows pinned at the bottom of the sidebar, with the sidebar sections scrolling above them), a call to `store.VisibleTodos(state, session)` in the sidebar todo section (identity until task 23.8 registers a filter), and the pure motion helpers in `render/blend.go` (`Blend`, `FadeIn`, `ShimmerIntensity`, `CellSpinner`), which return their final value while `tui.animations` is false. Task 23.7 wires the motion into `SpinnerFrame`, the Startup_Splash and the Update Dialog; task 23.2 uses `FadeIn` for the Turn_Footer and the notice rows.

### Package placement
| Group and rows | Criteria | Package and files | Core data |
|---|---|---|---|
| Turn footer, speed, notices: TLN-015, TLN-024, TLN-016 | 22.21 to 22.27 | `internal/tui/timeline` (`turnfooter.go`, `tps.go`, `notices_ext.go`), `prefs/ext22_turn.go` | `Message` fields `tokens_input`, `tokens_output`, `tokens_reasoning`, `tokens_cache_read`, `tokens_cache_write`, `time_created`, `time_completed`, `outcome`, `agent`, `model_id`, `turn_id`, `notice{source,state,session_id}`; tool parts counted by `Part.type` |
| Tool rows and the code-mode dialog: TLR-019, TLN-019, DLG-034 | 22.28, 22.29, 22.37 to 22.41 | `internal/tui/timeline/tools` (`permpending.go`, `toolimages.go`), `views/dialogs/codemode.go`, `prefs/ext22_tools.go`, `keys/ext22_tools.go` | `PermissionRequest{tool,target}` from the Event_Stream and `GET /api/permission/request`; tool `Part.data` (`input.code`, `output`, `error`, `time_created`, `time_updated`) |
| Media gallery and links: CMD-048, TLN-022 | 22.18 to 22.20, 22.30 to 22.32 | `internal/tui/views/dialogs` (`gallery.go`, `image.go` extended to `attachment` parts), `internal/tui/timeline/links.go`, `app/mouse_links.go`, `keys/ext22_gallery.go` | `Part.type` `attachment` and `file` with `data{name,mime,path,url,data,upload_id}`; `GET /api/session/{id}/message`; session ids from `GET /api/session` |
| Math and diagrams: TLN-008 | 22.33 to 22.36 | `internal/tui/timeline` (`math_parse.go`, `math_inline.go`, `math_block.go`, `diagram_flow.go`, `diagram_seq.go`, `mdext.go`) | none |
| Verbosity, fold, scrollbar, scroll on send: CMD-041, CMD-042, CMD-039, CMD-050 | 22.1 to 22.10 | `internal/tui/timeline` (`verbosity.go`, `activitysummary.go`, `compactfold.go`), `render/scrollbar.go`, `views/session/scrollbar.go`, `app/submit_scroll.go`, `prefs/ext22_view.go`, `keys/ext22_view.go` | `Part.type` `tool`, `reasoning`, `compaction` with its summary text |
| Layout and motion: SBP-011, KEY-018, SBP-005, HFS-008 | 22.42 to 22.50, 22.59, 22.60 | `internal/tui/views/session` (`sidebar_resize.go`, `sidebar_footer.go`), `app/mouse_resize.go`, `statefiles/layout.go`, `render` (`shimmer.go`, `fade.go`, `cellspinner.go`), `prefs/ext22_layout.go` | `GET /api/worktree` for the branch of the footer; `GET /api/info` is not needed |
| App commands and tab settings: CMD-004, CMD-051, CMD-022, CMD-024, RTE-014 | 22.11 to 22.17, 22.70 to 22.72 | `internal/tui/app` (`handlers_cmds22.go`, `tabs_settings.go`), `views/dialogs/debuginfo.go`, `views/session/todo_filter.go`, `store/ext22_todo.go`, `keys/ext22_cmds.go`, `prefs/ext22_tabs.go` | `GET /api/info`; todo tool parts of the session; `SessionInfo.directory` |
| Keys: KEY-006, KEY-019, KEY-024 | 22.51 to 22.58 | `internal/tui/keys` (`seq.go`, `seqmatch.go`, `ext22_jobs.go`; edits `keyseq.go`, `leader.go`, `resolve.go`, `ext_diff.go`), `views/composerui/jobtabs.go`, `views/panels` (`diffmenu.go`, `jobs22.go`; edits `diffviewer.go`), `api/jobs_ext22.go` | `GET /api/session/{id}/background`, `GET /api/shell`, `POST /api/shell/{id}/kill`, `POST /api/session/{id}/interrupt`, `GET /api/shell/{id}/output` |
| Workspace and path actions: DLG-032, RTE-012, DLG-031, PRM-020, LCH-017 | 22.61 to 22.69 | `internal/tui/views/dialogs` (`pathmenu.go` from 23.1, `wschanges.go`, `movedraft.go`, `workdirmenu.go`), `app/handlers_workspace22.go`, `prefs/ext22_newloc.go` | `GET /api/worktree`, `POST /api/worktree` with `session_id`, `PATCH /api/session/{id}/directory`, `GET /api/session/{id}/diff` |
| Prompt completion: PRM-019, PRM-005 | 22.73 to 22.75 | `internal/tui/composer` (`frecency.go`, `dirs.go`), `statefiles/frecency.go`, `views/composerui/rank22.go`, edits `controller.go` | `GET /api/session/{id}/find` |

### Design decisions
- **Turn_Footer.** `TurnFooter(msgs, tools, width, prefs)` is pure. A turn is the run of messages that share a `turn_id`, or the messages after one user message when `turn_id` is empty. The duration is `time_completed` of the last assistant message minus `time_created` of the user message that opened the turn. The agent name is title-cased in the `primary` token, as in the Composer footer. The width rules are the ones of the reference TUI: the model needs 28 columns, the duration is dropped from 28 to 35 columns. `outcome == "aborted"` adds `interrupted`.
- **Speed.** `TokensPerSecond(steps)` returns `Σ(output+reasoning) / (Σ(time_completed − time_created) / 1000)` and `ok=false` when either sum is not positive or a step has no `time_completed`. The reference TUI computes the same ratio for steps that have no first-token time, which is the only case the Core message can express. Live deltas are not used, so replayed history and live turns agree.
- **Notices.** `Message.notice.source` selects the row: `subagent`, `shell` and `codemode` become completion rows that read `state` (`completed`, `error`, `cancelled`); `goal` and every other source become the plain notice row. `notice.session_id` is the click target of a subagent row. The background-tool hint of the reference TUI is not built (no Core operation).
- **Tool images.** The OpenAPI `Part.data` is untyped, so `ToolImages(part)` decodes `data.output`, `data.metadata` and `data.attachments` tolerantly for items with a `mime` of `image/*` and a `data:` address or base64 body. A part with none yields no preview and no error. The preview box is `h*2` cells wide and `h` rows high with `h = clamp(termHeight/4, 4, 8)`, at most 3 boxes and a `+n more` box.
- **Permission pending.** The Core `PermissionRequest` has no call identifier. `PendingTool(requests, parts)` picks, for each request, the earliest part of the same session with status `running` whose tool name equals `tool` and whose input contains `target` as a value, and never picks a part twice. A part with no match stays unmarked. Questions already carry `call_id` and are not changed.
- **Code-mode dialog.** The dialog reads the live store part, so streamed input and late output appear without reopening. Duration is `time_updated − time_created` of the part because the Core part has no run-start time. JSON output is indented with `encoding/json`. The scroll and copy keys follow the Shell_Output_Dialog (21.70 to 21.72).
- **Media_Gallery.** `GalleryItems(messages)` returns the `attachment` and `file` parts in message order. The existing `imagesOf` only read `file` parts, so the image Dialog is extended to `attachment` parts and shares the decode path. Size comes from the decoded body length, from `os.Stat` of `path` when the file exists, or is left out.
- **Links.** `DetectLinks(line, inCode)` returns `[]LinkSpan{Start, End, Kind, Target}` over a logical line, using the pattern `https?://[^\s<>"'`]+` with trailing `),.;:!?]` trimmed and `url.Parse` validation, plus `ses_[A-Za-z0-9]+` for session links. The Timeline records spans per rendered row after wrapping, so a wrapped address maps every cell to one target. An `AddHitRegion("links")` resolves a click. A click counts only when press and release are on the same cell, no modifier is held and no selection exists, so the drag selection of 21.90 is not disturbed.
- **Math.** `LinearizeMath(src) (string, ok)` is a small recursive-descent parser over a fixed command table. It returns `ok=false` on an unknown command, unbalanced braces, more than 100,000 characters or depth above 256. Block math draws the linearized text in a box. A streaming fence keeps the last `ok` result in a per-block cache.
- **Diagrams.** `RenderFlow(src, width)` parses `flowchart` and `graph` lines of the forms `A[label] --> B(label)` and `A -->|text| B`, assigns layers by longest path, and draws boxes and arrows; `RenderSequence(src, width)` draws one column per participant and one row per message. Both return `ok=false` for any other syntax or when the result is wider than `width`, and the caller falls back to the code block.
- **Verbosity.** `ApplyVerbosity(rows, level, expanded)` is pure. `low` collapses each run of tool, reasoning and instruction rows of one message into an Activity_Summary with counts by kind; `medium` returns the rows unchanged; `high` sets every group expanded. Cycling is `Next(level)`.
- **Compaction fold.** `FoldState` is a set of folded compaction message ids. `Foldable(row)` is true only for a completed compaction with a non-empty summary. Find forces an unfold, as for groups.
- **Scrollbar.** `ScrollThumb(total, view, offset, track) (pos, size int)` returns `size = max(1, round(track*view/total))` and `pos = round((track-size)*offset/(total-view))`, and `size = 0` when `total <= view`. The decorator reserves 2 columns (one blank, one bar) and the Timeline width shrinks by 2 while the bar shows.
- **Pane resize.** `ClampSidebar(w, total)` returns `min(max(w, 24), max(24, min(60, total-44)))`. The state machine `Resize{down, moved, lastClick}` takes press, motion and release events and returns the new width and a `commit` flag, with the reset to 32 when two presses on the handle are less than 300 ms apart and no motion happened. The width is written to `layout.json` on commit only. The handle's click target is the sidebar edge column and the column before it.
- **Key_Sequence.** `KeySeq` gains `Tail []Chord`. `MatchSeq(res, ctx, pending, chord)` returns `NoMatch`, `Prefix` or `Exact`. `Machine` keeps `pending []Chord` with the same deadline as the leader (2 s, injected clock). `Exact` wins when a binding is both a prefix and complete and no longer binding exists. A `NoMatch` clears the pending chords and handles the new chord alone. Sequences apply only in contexts that bind one; the Composer text input never starts one.
- **Composer_Job_Tabs.** `JobTabs(counts, active)` returns the tab list and `DefaultTab(counts)` returns the first tab with busy items in the order subagents, jobs, shells, terminals, else subagents. Rows come from `GET /api/session/{id}/background`, `GET /api/shell`, running `codemode` tool parts and `TermHub`. The row is a composer row hook, and `Panes` and `Render` both count it.
- **Diff file menu.** `MenuItems(file, marked, local)` returns the item list and `ClampMenu(x, y, w, h)` keeps the menu on screen. `Open file` shows only when `os.Stat` finds the file under the project directory.
- **Sidebar footer.** `ShortenPath(path, home, width)` replaces the home directory by `~` and cuts from the left with `…`. The branch comes from the `GET /api/worktree` entry whose `directory` equals the session directory; there is no branch for the project folder because the Core has no VCS operation, so the footer then shows the path only.
- **Path_Menu.** `PathMenuItems(path, env)` lists `Copy path` always and `Reveal folder` only when `env` is local (no `SSH_CONNECTION` or `SSH_TTY`), the folder exists and `exec.LookPath` finds the opener. `term.OpenPath(env, path)` runs `xdg-open`, `open` or `explorer` with the path as the only argument and a 5 s timeout, never through a shell.
- **Workspace moves.** `MoveSession` shows the changes Dialog from `GET /api/session/{id}/diff` (mode `git`), then `PATCH /api/session/{id}/directory`. `MoveDraft` calls `POST /api/worktree {branch, project_id, session_id}`, which switches the session, so the draft stays in place because the session id is unchanged. Neither moves uncommitted changes, and the Dialog says so.
- **New-session location.** `NewLocation(mode, projectDir, current)` returns the directory to patch: `current` when mode is `inherit`, `current` is not empty and differs from the project directory, else empty.
- **Tab settings.** `TabsVisible(mode, scope, tabs, active)` returns the tabs to draw and whether to draw the strip. `auto` equals the 20.35 rule. `TabGlyph(tab, indicators, frame)` returns the number or the status glyph.
- **Frecency.** `Frecency{path, frequency, lastOpen}` lives in `frecency.json` with at most 1000 entries, newest first. `Score(e, now) = frequency / (1 + days(now − lastOpen))`. `Rank(paths, scores)` sorts by `1/(i+1) * (1 + score)` with a stable sort. Paths are absolute (project directory joined with the Core's relative path).
- **Directory completion.** `DirRows(paths, query, limit)` takes the unique ancestor directories of the Core result paths, keeps those whose last segment contains the query as a subsequence, sorts by depth then name and returns at most 5 with a trailing `/`.
- **Motion.** `ShimmerIntensity(t, x, n)` returns a value in [0,1] for column x of n at time t, with a period of 1200 ms. `Blend(from, to, f)` mixes two colors by `f` in [0,1]. `CellSpinner(frame)` cycles the eight single-dot braille patterns. With `tui.animations` false, all three return the final value: intensity 0, blend 1, glyph `▪`.
- **Clear session.** The handler closes the tab and navigates to the Home_View with the model, agent and variant of the closed session carried in the Composer state. No Core call is made until the first prompt.
- **Todo filter.** `HideCompleted(items)` returns the items whose status is not `completed`. The hidden flag is keyed by session and by a hash of the todo list at the time of the command, so a new Core todo list unhides.
- **Debug dialog.** `DebugRows(env)` is pure over a snapshot struct, so the test needs no terminal. It lists no environment values except `TERM`, `COLORTERM` and `TERM_PROGRAM`.

### Correctness Properties

### Property 82: Frecency ranking keeps the Core paths and orders by score
*For any* list of paths from the Core and any set of Frecency entries, the ranked list holds exactly the same paths with no path added, lost or repeated, paths with no entry keep their Core order relative to each other, and for two paths with equal Core position a higher Frecency_Score never ranks lower; and *for any* entry, the Frecency_Score decreases as the time since last use grows and increases with the use count, and the stored list never holds more than 1000 entries.
**Validates: Requirements 22.73, 22.74**

### Property 83: Link detection finds valid addresses only and maps wrapped cells
*For any* text, every Link_Span lies inside the text, no two spans overlap, no span lies in inline code or a code block, every URL span parses as an `http` or `https` address and does not end with a trailing punctuation character, every session span starts with `ses_`, and *for any* wrap width, every cell of a wrapped span resolves to the same target.
**Validates: Requirements 22.30, 22.31, 22.32**

### Property 84: Verbosity levels filter consistently
*For any* list of rows, `medium` returns the rows unchanged; `high` shows every part that `medium` shows with its groups expanded; at `low` the counts in each Activity_Summary add up to the number of collapsed parts, no part is lost, and expanding the summary shows exactly those parts in their order; and cycling three times returns the starting level.
**Validates: Requirements 22.6, 22.7, 22.8**

### Property 85: Scrollbar geometry stays inside the track
*For any* content height, viewport height, offset and track height with a positive track, the thumb has a size of at least 1 and at most the track, a position from 0 to the track minus the size, the position is 0 at offset 0 and the track minus the size at the last offset, the position never decreases as the offset grows, and no thumb is drawn when the content fits the viewport.
**Validates: Requirements 22.4, 22.5**

### Property 86: Sidebar width stays in bounds and resets
*For any* terminal width of at least 100, any pointer column and any sequence of press, motion and release events, the sidebar width is at least 24 and at most the smaller of 60 and the terminal width minus 44; a drag that never moves leaves the width unchanged; two presses less than 300 ms apart without motion give width 32; and the width is committed only on release after motion or reset.
**Validates: Requirements 22.47, 22.48, 22.49**

### Property 87: Key sequences resolve to the bound action or fall back
*For any* set of Key_Sequence bindings in one context and any chord stream, an action runs exactly when the pending chords equal a bound sequence, a chord that continues no sequence is handled as a single chord with nothing lost, a pending sequence older than 2 seconds is discarded, and a context that binds no sequence never holds a pending chord.
**Validates: Requirements 22.56, 22.57, 22.58**

### Property 88: Math and diagram rendering is bounded and falls back to the source
*For any* input text, rendering a formula or a diagram returns lines no wider than the width and does not panic, input that fails to parse, exceeds the limits or does not fit returns the source unchanged as a code block, rendering the same input twice gives the same lines, and *for any* prefix of a valid formula given while streaming, the shown result is either the render of that prefix or the render of the last valid prefix.
**Validates: Requirements 22.33, 22.34, 22.35, 22.36**

### Property 89: Tokens per second is the token sum over the time sum
*For any* list of assistant messages with tokens and times, the speed equals the sum of output and reasoning tokens divided by the sum of durations in seconds, scaling all durations by a factor divides the speed by it, the speed is absent when either sum is not positive, and it is never negative.
**Validates: Requirements 22.24, 22.25**

### Property 90: The Turn_Footer follows the turn and the width
*For any* turn, its duration equals the completion time of the last assistant message minus the creation time of the first user message of the turn and is never negative, the tool count equals the number of tool parts, the footer lines are no wider than the width, the model is shown exactly when the width is at least 28, the duration is shown exactly when the width is below 28 or at least 36, and `interrupted` is shown exactly when the outcome is `aborted`.
**Validates: Requirements 22.21, 22.22, 22.23**

### Property 91: A pending permission marks at most one running tool row
*For any* list of tool parts and pending permission requests, each request marks at most one part, only a running part of the same session whose tool name equals the request tool and whose input holds the target is marked, no part is marked twice, and after the request is replied no part is marked by it.
**Validates: Requirements 22.37, 22.38**

### Property 92: The Path_Menu lists only the actions that can run
*For any* path and environment, `Copy path` is listed, `Reveal folder` is listed exactly when the environment is local, the folder exists and the opener is found, the opener is called with the path as its only argument, and `ShortenPath` returns text no wider than the width that starts with `~` exactly when the path is below the home directory and is not cut.
**Validates: Requirements 22.59, 22.61, 22.62**

### Property 93: Gallery navigation stays in range
*For any* list of attachments, the gallery holds the `attachment` and `file` parts in message order, any sequence of next and previous keys leaves the index from 0 to the count minus 1, and next applied as many times as there are items returns to the starting index.
**Validates: Requirements 22.18, 22.19**

### Property 94: Shimmer and fade stay in range and stop when animations are off
*For any* time, column and width, the shimmer intensity is from 0 to 1 and repeats after 1200 ms, the blend of two colors with a factor from 0 to 1 lies between them in each channel and gives the first color at 0 and the second at 1, and while animations are off the shimmer, fade and cell spinner return the final text color, the final blend and the glyph `▪`.
**Validates: Requirements 22.42, 22.43, 22.44, 22.45**

### Property 95: Compaction folding is an involution on foldable rows
*For any* list of rows and any toggle sequence, only completed compactions with a non-empty summary change state, toggling the same row twice restores its state, and a row that matches the find text is unfolded.
**Validates: Requirements 22.9, 22.10**

### Property 96: Tab visibility follows mode, scope and count
*For any* list of tabs, active tab, mode, scope and indicator setting, `off` shows no strip, `on` shows it for one or more tabs, `auto` shows it exactly for more than one tab, scope `directory` shows only tabs whose directory equals the active directory and always the active tab, and the glyph of a tab is its number for `numbers` and one of the four status glyphs for `status`.
**Validates: Requirements 22.70, 22.71, 22.72**

### Property 97: Hiding completed todos keeps the rest
*For any* todo list, the hidden view holds exactly the items whose status is not `completed` in their original order, the hidden and shown items together equal the list, and a different list restores the full view.
**Validates: Requirements 22.13, 22.14**

### Property 98: Composer job tab selection is valid
*For any* counts of busy and idle items per tab, the tab row lists only the tabs that have items, the default tab is the first busy tab in the order subagents, jobs, shells, terminals and `Subagents` when none is busy, and any sequence of left and right keys leaves the active tab in the list and returns to the start after as many steps as there are tabs.
**Validates: Requirements 22.51, 22.52**

### Property 99: The sidebar footer fits the sidebar
*For any* path, home directory, width of at least 8, branch and version text, every footer line is no wider than the width, the branch suffix is kept in full when the width allows it, and the version line is the version text or `dev` when it is empty.
**Validates: Requirements 22.59, 22.60**

### Property 100: A new session inherits only a different worktree directory
*For any* mode, project directory and current directory, `NewLocation` returns the current directory exactly when the mode is `inherit` and the current directory is not empty and differs from the project directory, and returns the empty value otherwise.
**Validates: Requirements 22.68, 22.69**

### Property 101: Directory completion derives from the Core paths
*For any* list of file paths and query, every directory row is an ancestor directory of at least one returned path, ends with `/`, has a last segment that contains the query as a subsequence, no directory is repeated, and at most 5 rows are returned.
**Validates: Requirements 22.75**

### Error handling and testing additions (Requirement 22)
- Every Core call in this requirement shows the Core message in an error toast and leaves the previous state in place: moving a session (22.64), the Draft_Move (22.67), the inherited directory (22.69), the debug info request (22.16), the gallery message load (22.20).
- Rendering never fails: a math, diagram or image that cannot be drawn becomes its source or `No preview` (22.29, 22.36). A panic in a Turn_Footer or notice row becomes an error row as before.
- The state files `layout.json` and `frecency.json` use the atomic write and the in-memory fallback of 15.9.
- Properties 82 to 101 use `pgregory.net/rapid` with at least 100 iterations, each tagged `Feature: bellu-code-tui, Property N`.
- Golden frames at 80x24 and 120x40 cover the Turn_Footer in three widths, the notice rows, the tool image row, the pending tool row, the code-mode Dialog, the Media_Gallery, the Debug Dialog, the Path_Menu, the working-directory menu, the changes Dialog, the Scrollbar, the Activity_Summary, the folded compaction, the sidebar with footer at two widths, the job tabs, the diff file menu, the tab strip in the three settings, and math and diagram blocks. PTY tests cover the drag of the Pane_Handle and the opener fallback.
- `go run ./tools/tuicheck parity --report` shows no row of Requirement 22 as `missing` except the exclusions (22.76).
