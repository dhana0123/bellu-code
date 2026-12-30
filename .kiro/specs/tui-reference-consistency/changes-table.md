# Table of Changes: Bellu TUI to the reference TUI

This table is the input of the spec. It was built from the reference TUI source (`config/keybind.ts`, `app.tsx`, `routes/session/index.tsx`, `routes/home.tsx`, `component/*`, `feature-plugins/*`, `config/index.tsx`, `component/dialog-config.tsx`) and from the Bellu defaults (`internal/tui/keys` including every `ext*.go`, `internal/tui/prefs`, `internal/tui/views`, `internal/tui/app`, `internal/tui/composer`). The reference TUI is only ever called "the reference TUI".

Reading guide:
- `<leader>` is `ctrl+x` in both. A comma between chords means several default chords for one action.
- Change values: **match** (already equal, keep), **move** (the action stays, its default chord changes), **unbind** (no default chord, still reachable from the Command_Palette), **default off** (a UI element or option is off by default), **rename** (title, label or wording changes), **reorder** (same items, other order), **keep** (Bellu-only, unchanged because it takes no common key).
- "palette" means the Command_Palette row stays and the chord is removed.
- Bellu ids use the existing action ids of `internal/tui/keys`.

## A. Leader key and every default leader sequence

| Area | Item (action or UI element) | Reference TUI default | Bellu now | Change | Note |
|---|---|---|---|---|---|
| Leader | Leader key | `ctrl+x` | `ctrl+x` | match | |
| Leader | Leader timeout | 2000 ms, configurable (`leader.timeout`) | 2 s fixed constant | match | Make it configurable through the same setting name. |
| Leader | Pending state | Prompt dims while the leader is pending; Esc and Backspace clear or pop the pending sequence; an unmatched key after the leader is swallowed | Which-key panel opens; footer shows "leader: waiting for key" | rename | See section H for the panel. Dim the prompt and swallow the unmatched key. |
| Leader | `<leader>q` | Exit; also "View queued prompts" while prompts are queued | Exit | move | Same chord, two meanings as in the reference TUI: queued prompts first when any exist, else exit. |
| Leader | `<leader>e` | Open external editor | Open external editor | match | |
| Leader | `<leader>t` | Toggle terminal pane | Theme list | move | Theme list loses the chord (palette "Switch theme"). Terminal toggle takes it. |
| Leader | `<leader>b` | Toggle sidebar | Toggle sidebar (session context) | match | |
| Leader | `<leader>s` | View status | Status | match | |
| Leader | `<leader>x` | Export session | Export session | match | |
| Leader | `<leader>n` | New session | New session | match | |
| Leader | `<leader>l` | List sessions | Session list | match | |
| Leader | `<leader>g` | Session timeline (jump to message) | Go home | move | "Go home" is unbound (palette "New session" covers it). `<leader>g` becomes "Jump to message". |
| Leader | `<leader>f` | Find in session (also `super+f`) | Panel: files | move | Find takes `<leader>f`. Files panel is unbound (palette). |
| Leader | `<leader>i` | View media (session) and image attachments (prompt) | Toggle timestamps | move | Timestamps toggle is unbound. `<leader>i` opens the media viewer. |
| Leader | `<leader>w` | Close current tab | Panel: worktrees | move | Worktrees panel is unbound (palette "Manage workspaces"). |
| Leader | `<leader>c` | Compact the session | Compact session | match | |
| Leader | `<leader>y` | Copy message (last assistant message) | Fallback only for "Copy selection" | move | Becomes the primary chord of "Copy last assistant message". |
| Leader | `<leader>u` | Undo message | Undo | match | |
| Leader | `<leader>r` | Redo message | Redo | match | |
| Leader | `<leader>m` | List models | Model list | match | |
| Leader | `<leader>a` | List agents | Agent list | match | |
| Leader | `<leader>return` | Queue prompt | Queue prompt (`<leader>enter`) | match | Same key; spell it `return` in docs and config like the reference TUI. |
| Leader | `<leader>1` to `<leader>9`, `<leader>0` | Select tab 1 to 10 (when tabs are on) or quick-switch slot 1 to 9 (tabs off); `ctrl+1` to `ctrl+0` also select a tab | Slots 1 to 9 only; `<leader>0` is Update | move | Add slot 10 on `<leader>0`; add `ctrl+digit` as extra chords. Update loses `<leader>0`. |
| Leader | `<leader>left`, `<leader>right` | Focus session pane, focus right pane | Previous tab, next tab | move | Pane focus takes both. Tab next and previous move to `ctrl+tab` and `alt+down` (see section B). |
| Leader | `<leader>down` | Select terminal | Subagent sessions | move | Subagent picker moves to plain `down` (section B). |
| Leader | `<leader>up` | Close terminal pane | none | move | New. |
| Leader | `<leader>p` | Play or pause the picture-in-picture video | Panel: context and token statistics | unbind | Bellu has no picture-in-picture video. Context panel stays in the palette. |
| Leader | `<leader>o` | Open the picture-in-picture video in the viewer | Toggle tool detail | unbind | Tool detail is controlled by Verbosity (section G). |
| Leader | `<leader>h` | none (Help is palette only) | Help | unbind | Palette "Help". |
| Leader | `<leader>k` | none | Toggle thinking | unbind | Palette "Toggle thinking blocks visibility". |
| Leader | `<leader>d` | none | Panel: changed files and diffs | unbind | Palette "Open diff viewer". |
| Leader | `<leader>j`, `Q`, `z`, `v`, `T` | none | Panels: tasks, queue, schedules, artifacts, terminal | unbind | Palette only. Queue panel is reached by `<leader>q`. Terminal panel uses `<leader>t`. |
| Leader | `<leader>/` and `<leader>?` | none and none (find is `<leader>f`) | Search, Find in session | unbind | Search dialog is the Command_Palette (it also finds sessions by id). |
| Leader | `<leader>J` | none (timeline is `<leader>g`) | Jump to message | move | See `<leader>g`. |
| Leader | `<leader>]` and `<leader>[` | `super+alt+]` and `super+alt+[` (next and previous user message) | Next and previous user message | move | Chords move off the leader. Add a palette fallback because `super` is rarely reported. |
| Leader | `<leader>M`, `<leader>N` | `f2` and `shift+f2` (recent model cycle) | Cycle recent model forward and back | move | |
| Leader | `<leader>.` and `<leader>,` | none (favorite cycle is palette only) | Cycle favorite model | unbind | |
| Leader | `<leader>W`, `<leader>R` | `<leader>w` and `ctrl+shift+t` | Close tab, reopen tab | move | |
| Leader | `<leader>Z`, `<leader>L` | none (stash is palette only) | Stash prompt, stash list | unbind | Add "Stash pop" to the palette. |
| Leader | `<leader>E` | none | Toggle terminal title | unbind | |
| Leader | `<leader>ctrl+z` | `ctrl+z` (suspend, not on Windows) | Suspend | move | Plain `ctrl+z`. Where suspend is unavailable, `ctrl+z` is input undo. |
| Leader | `<leader>H` | none | Open documentation | unbind | |
| Leader | `<leader>I`, `<leader>Y` | none | Copy session ID, copy transcript | unbind | |
| Leader | `<leader>A` | none | Toggle light and dark mode | unbind | |
| Leader | `<leader>!` | none | Error details | unbind | The error row and toast open it. |
| Leader | `<leader>@`, `<leader>#` | none | Connect provider, MCP servers | unbind | |
| Leader | `<leader>O` | `ctrl+o` | Open recent session or project | move | |
| Leader | `<leader>%` | none | Select reasoning variant | unbind | `ctrl+t` cycles variants. |
| Leader | `<leader>K`, `<leader>U`, `<leader>X`, `<leader>=` | none | Skills, fork, workspaces, create worktree | unbind | |
| Leader | `<leader>V` | none | Open the diff viewer | unbind | |
| Leader | `<leader>'` and `<leader>"` | `<leader>left`, `<leader>right` | Pane focus | move | |
| Leader | `<leader>`` ` ``, `>`, `G` | none | Terminal theme, reload configuration, diagnostics | unbind | |
| Leader | `<leader>}`, `{`, `(`, `)` | `alt+shift+down`, `alt+shift+up`, none, `ctrl+i` | Unread tabs, tab history | move | Unread tabs and history forward move. History back is unbound. |
| Leader | `<leader>$`, `<leader>&` | none | Session statistics, component gallery | unbind | Gallery stays hidden unless enabled. |
| Leader | `<leader>~` | `<leader>t` | Toggle terminal panel | move | Duplicate of `<leader>t` above. |
| Leader | `<leader>^`, `-`, `_` | none | Jump to last user message, go to error, go to request | move | Last user message gets `alt+end`. The other two are unbound. |
| Leader | `<leader>tab` | none | Run the toast action | unbind | Click or palette only. |
| Leader | `<leader>;` | none | Toggle markdown source | unbind | Setting "Markdown" (section G). |
| Leader | `<leader><` | `up` (go to parent session) | Back to parent session | move | |
| Leader | `<leader>+` | none | View shell output | unbind | |
| Leader | `<leader>ctrl+n`, `ctrl+t`, `ctrl+g`, `ctrl+d`, `ctrl+e`, `ctrl+b`, `ctrl+k`, `ctrl+y`, `ctrl+o`, `ctrl+w`, `<leader>alt+n` | none | Clear session, clear and show completed todos, debug info, view media, show jobs, script details, cycle turn summary, tokens per second, working directory, move draft | unbind | "Clear session" and "View debug info" stay in the palette with the reference titles. View media moves to `<leader>i`. Every other Bellu-only row stays palette only. |

## B. Non-leader keys

| Area | Item (action or UI element) | Reference TUI default | Bellu now | Change | Note |
|---|---|---|---|---|---|
| Global | Command palette | `ctrl+p`, `ctrl+shift+p`, `super+k` | `ctrl+p` | move | Add the two extra chords. |
| Global | Exit | `ctrl+c`, `ctrl+d`, `<leader>q` | `<leader>q` only | move | `ctrl+c` clears the prompt when it has text, else exits; `ctrl+d` exits when the prompt is empty and deletes a character otherwise. |
| Global | Interrupt | `escape` (second press confirms) | `esc` (second press confirms) | match | |
| Global | Agent cycle | `shift+tab` | `tab` next, `shift+tab` previous | move | `tab` only completes autocomplete. Previous agent is unbound (palette). |
| Global | Variant cycle | `ctrl+t` | `ctrl+t` | match | |
| Global | Model cycle recent | `f2`, `shift+f2` | `<leader>M`, `<leader>N` | move | |
| Global | Open menu (recent sessions and projects) | `ctrl+o` | `<leader>O` | move | |
| Global | Suspend | `ctrl+z` | `<leader>ctrl+z` | move | |
| Global | Rename session | `ctrl+r` | none | move | New default. |
| Global | Background blocking tools | `ctrl+b` | not present | keep | No equivalent action; leave unbound if added later. |
| Global | Pin session (list dialog) | `ctrl+f` | `ctrl+o` in the list | move | |
| Session | Page up and down | `pageup`/`pagedown`, `ctrl+alt+b`/`ctrl+alt+f` | `pgup`/`pgdn` | move | Add the second chords. |
| Session | Line up and down | `ctrl+alt+y`, `ctrl+alt+e` | `ctrl+alt+y`, `ctrl+alt+e` | match | |
| Session | Half page up and down | `ctrl+alt+u`, `ctrl+alt+d` | `ctrl+u`, `ctrl+d` | move | `ctrl+u` and `ctrl+d` belong to the prompt (delete to line start, delete character). |
| Session | First message | `ctrl+g`, `home`, `alt+home` | `home` | move | |
| Session | Last message | `ctrl+alt+g`, `end` | `end` | move | |
| Session | Last user message | `alt+end` | `<leader>^` | move | |
| Session | Next and previous message, next and previous user message | none, none, `super+alt+]`, `super+alt+[` | `<leader>]`, `<leader>[` | move | |
| Session | Subagent picker and parent | `down` (child first), `up` (parent), `right` and `left` (next and previous child) | `<leader>down`, `<leader><` | move | Active only when the prompt cannot use the arrow. |
| Session | Tab next and previous | `ctrl+tab`, `alt+down`; `ctrl+shift+tab`, `alt+up` | `<leader>right`, `<leader>left` | move | |
| Session | Tab reopen | `ctrl+shift+t` | `<leader>R` | move | |
| Session | Permission prompt fullscreen | `ctrl+f` | `ctrl+f` | match | |
| Session | Queued prompt: undo, delete | `ctrl+u`, `ctrl+d` | not present | move | Added with the queued prompts dialog. |
| Session | Verbosity cycle | none | `alt+e` | unbind | `alt+e` is "end of visual line" in the prompt. |
| Session | Scrollbar, scroll on send, compaction, activity toggles | none | `alt+s`, `alt+w`, `alt+c`, `alt+x` | unbind | Settings dialog entries replace them. |
| Session | Theme lock, animations, file context, diff wrapping, paste summary | none | `alt+l`, `alt+,`, `alt+.`, `alt+/`, `alt+\` | unbind | Palette only. |
| Session | Terminal pane keys | none | `alt+` backtick, `=`, `;`, `'`, `-` | unbind | Pane actions use `<leader>t`, `<leader>down`, `<leader>up`. New terminal is palette only. |
| Session | Copy selection | none (copy behavior is a setting) | `ctrl+shift+c` | keep | Terminal convention, no common key taken. |
| Prompt | Submit | `return` | `enter` | match | Name `return` in docs. |
| Prompt | Newline | `shift+return`, `ctrl+return`, `alt+return`, `ctrl+j` | `shift+enter`; `ctrl+j` fallback | move | Four default chords. |
| Prompt | Clear input | `ctrl+c` | `ctrl+l` | move | `ctrl+l` has no default. |
| Prompt | Paste | `ctrl+v` | `ctrl+v`, fallback `alt+v` | match | Drop the `alt+v` fallback. |
| Prompt | History previous, next | `up`, `down` | `up`, `down` | match | |
| Prompt | Move left, right | `left`, `ctrl+b`; `right`, `ctrl+f` | arrows only | move | Add `ctrl+b`, `ctrl+f`. |
| Prompt | Line home, end | `ctrl+a`, `ctrl+e` | `ctrl+a` is select all | move | Select all moves to `super+a`. |
| Prompt | Select line home, end | `ctrl+shift+a`, `ctrl+shift+e` | none | move | |
| Prompt | Visual line home, end and their selections | `alt+a`, `alt+e`, `alt+shift+a`, `alt+shift+e` | none | move | |
| Prompt | Buffer home and end | none | `ctrl+home`, `ctrl+end` | unbind | |
| Prompt | Select to buffer start, end | `shift+home`, `shift+end` | select to line start, end | move | |
| Prompt | Select left, right, up, down | `shift+left`, `shift+right`, `shift+up`, `shift+down` | left and right only | move | Add up and down. |
| Prompt | Delete line | `ctrl+shift+d` | none | move | |
| Prompt | Delete to line end, to line start | `ctrl+k`, `ctrl+u` | `ctrl+k`; `alt+u` | move | |
| Prompt | Delete character | `ctrl+d`, `delete`, `shift+delete` | `delete` | move | |
| Prompt | Backspace | `backspace`, `shift+backspace` | `backspace` | match | |
| Prompt | Undo, redo | `ctrl+-`, `super+z`; `ctrl+.`, `super+shift+z` | `ctrl+z`; `ctrl+y`, `ctrl+shift+z` | move | Undo `ctrl+z` only where suspend is unavailable. |
| Prompt | Yank | none | `alt+y` | unbind | Kill ring stays internal. |
| Prompt | Word forward, back | `alt+f`, `alt+right`, `ctrl+right`; `alt+b`, `alt+left`, `ctrl+left` | `alt+f`, `alt+b` | move | |
| Prompt | Select word forward, back | `alt+shift+f`, `alt+shift+right`; `alt+shift+b`, `alt+shift+left` | `ctrl+shift+right`, `ctrl+shift+left` | move | |
| Prompt | Delete word forward | `alt+d`, `alt+delete`, `ctrl+delete` | `alt+d`; `ctrl+delete` fallback | match | |
| Prompt | Delete word back | `ctrl+w`, `ctrl+backspace`, `alt+backspace` | `ctrl+w` | move | |
| Autocomplete | Previous, next | `up`/`ctrl+p`, `down`/`ctrl+n` | `up`, `down` | move | Add `ctrl+p`, `ctrl+n`. |
| Autocomplete | Hide, select, complete | `escape`, `return`, `tab` | `esc`, `enter`; `tab` is next agent | move | `tab` completes. |
| Dialogs | Previous, next | `up`/`ctrl+p`, `down`/`ctrl+n` | same | match | |
| Dialogs | Page, home, end, submit | `pageup`, `pagedown`, `home`, `end`, `return` | same | match | |
| Dialogs | Cancel | `escape` | `esc` | match | |
| Dialogs | Session list: delete, rename, pin, all projects | `ctrl+d`, `ctrl+r`, `ctrl+f`, `ctrl+a` | `ctrl+d`, `ctrl+r`, `ctrl+o` pin | move | Pin moves; add `ctrl+a` all projects. |
| Dialogs | Model list: providers, favorite | `ctrl+a`, `ctrl+f` | `ctrl+o` providers, `ctrl+f` favorite, `ctrl+e` effort | move | Providers moves. Effort leaves the dialog (palette "Switch model variant"). |
| Dialogs | MCP list toggle | `space` | `tab` connect or disconnect | move | |
| Dialogs | Workspaces: new, move, delete, refresh | `ctrl+a`, `ctrl+m`, `ctrl+d`, `ctrl+r` | `ctrl+a`, `ctrl+d`, `ctrl+r` | match | Add move (`ctrl+m`). |
| Dialogs | Worktree name generate | `tab` | `ctrl+g` | move | |
| Diff viewer | Close | `escape`, `q` | `esc`, fallback `q` | match | `q` becomes a primary chord. |
| Diff viewer | Scroll line | `j`/`down`, `k`/`up` | `j`, `k`; arrows fallback | match | |
| Diff viewer | Page | `pagedown`/`ctrl+f`, `pageup`/`ctrl+b` | `pgdn`/`space`, `pgup`/`b` | move | `space` and `b` are dropped. |
| Diff viewer | Half page | `ctrl+d`, `ctrl+u` | `ctrl+d`, `ctrl+u` | match | |
| Diff viewer | Start, end | `gg`/`home`, `shift+g`/`end` | `g g`, `G` | match | |
| Diff viewer | Next and previous hunk | `]`, `[` | `]`, `[` | match | |
| Diff viewer | Next and previous file | `n`/`alt+down`, `p`/`alt+up` | same | match | |
| Diff viewer | File tree, single patch, source, view, full screen, reviewed, help | `b`, `s`, `d`, `v`, `f`, `m`, `?` | `t`, `s`, `o`, `v`, `f`, `m`, `?` | move | Tree `b`, source `d`. |
| Diff viewer | File menu, reload | none | `.`, `r` | unbind | Mouse and palette only. |
| Which-key | Toggle panel, layout, pending preview | `ctrl+alt+k`, `ctrl+alt+shift+k`, `ctrl+alt+shift+p` | none | move | New chords. Group, scroll and page chords as in the reference TUI. |

## C. Command palette

| Area | Item (action or UI element) | Reference TUI default | Bellu now | Change | Note |
|---|---|---|---|---|---|
| Palette | Dialog title and placeholder | "Commands" and "Search commands" | "Command palette"; footer "enter run  esc cancel" | rename | |
| Palette | Contents | Only commands marked for the palette (about 70). Scroll, line, page, message-navigation, input-editing and diff-internal actions are not listed | Every registered action (193 rows) | reorder | Hide navigation, editing, diff-internal and terminal-pane rows. Bellu-only features stay listed. |
| Palette | First group (empty search) | "Suggested": Switch session (when sessions exist), New session (in a session), Switch model, Connect an integration (when none), Open settings, View status | none | default off | Add "Suggested". Hidden while searching. |
| Palette | Group order | Suggested, Session, Agent, Integration, System, then Prompt, VCS and plugin groups | Session, Model, Agent, Theme, Prompt, Timeline, View, App, Dialog | reorder | Groups Model, Theme, Timeline, View, App, Dialog disappear. |
| Palette | Group shown while searching | Group is a column, title is plain | Title is prefixed "Category: Title" | rename | |
| Palette | Row hint | Shortcut on the right; group and shortcut as search footer | Shortcut on the right | match | |
| Palette | Disabled commands | Hidden when `enabled` is false | Shown as "disabled" | rename | Hide them (Redo without a reverted message, tabs while tabs are off). |
| Palette | Settings rows | Settings entries are appended and open the Settings dialog | none | default off | Add settings rows (section G). |
| Palette | Session | Switch session; New session; Clear session; Open session or project; Rename session; Jump to message; Find in session; Fork session; Compact session; Undo previous message; Redo; Copy last assistant message; Copy session ID; Copy session transcript; Export session transcript | "Session list", "New session", "Clear session", "Compact session", "Undo", "Redo", "Export session", "Copy session ID", "Copy session transcript", "Jump to message", "Find in session", "Fork session", "Open recent session or project" | rename | Use the reference titles and this order. |
| Palette | Tabs (visible while tabs are on) | Next tab; Previous tab; Next unread tab; Previous unread tab; Close tab; Reopen closed tab; Switch to tab 1 to 10 | "Go to tab N", "Next tab", "Previous tab", "Close tab", "Reopen closed tab", "Next unread tab", "Previous unread tab", "Tab history back and forward" | rename | "Switch to tab N". Tab history rows leave. Quick-slot rows ("Switch to session in quick slot N") show while tabs are off. |
| Palette | Agent group | Switch model; Model cycle; Model cycle reverse; Favorite cycle; Favorite cycle reverse; Switch agent; View usage; MCP servers; Agent cycle; Variant cycle; Switch model variant; Agent cycle reverse | "Model list", "Cycle recent model", "Cycle recent model backward", "Cycle favorite model", "Agent list", "MCP servers", "Next agent", "Previous agent", "Cycle reasoning variant", "Select reasoning variant" | rename | Reference titles and order. "View usage" is new only if Core data exists; otherwise omit. |
| Palette | Integration | Connect an integration | "Connect provider" | rename | |
| Palette | System group | Show release highlights; Open settings; View status; Update; Pair device; Restart service; Reload configuration; View debug info; Switch theme; Switch to light or dark mode; Lock or unlock theme mode; Help; Open docs; Exit the app; Toggle debug panel; Toggle console; Suspend terminal; Enable or disable terminal title, animations, file context, diff wrapping, paste summary | "Status", "Theme list", "Help", "Open documentation", "Exit", "Reload configuration", "Show diagnostics", "Update", "Toggle light/dark mode", "Lock theme mode", "Terminal theme", "Suspend", "Toggle terminal title", "Toggle animations", ... | rename | Reference titles. Enable and disable titles follow the current state as today. Pair device, Restart service, Release highlights, debug panel and console: omit (no Bellu feature). |
| Palette | Prompt group | Clear prompt; Queue prompt; Remove editor context; View image attachments; Open editor; Skills; Stash prompt; Stash pop; Stash list; Change working directory; Manage workspaces | "Composer: ..." and "Stash prompt", "Stash list", "Skills", "Open external editor", "Working directory", "Workspaces (worktrees)" | rename | Drop the "Composer:" prefix. |
| Palette | Session-view toggles | Toggle session scrollbar; Group related tool calls or Show tool calls individually; Verbosity: Low; Toggle compaction summary; Toggle thinking blocks visibility; Toggle subagent picker; View media; View queued prompts; Go to parent session; Background blocking tools | "Verbosity: Medium", "Show session scrollbar", "Scroll on send", "Toggle compaction summary", "Toggle activity summary", "Toggle thinking", "Toggle tool detail", "Toggle timestamps" | rename | Drop "Toggle timestamps" and "Toggle tool detail" (replaced by Verbosity). |
| Palette | Diff and panes | Open diff viewer (group VCS); Focus session pane; Focus right pane; Show or hide sidebar; Show or hide terminal pane; Select terminal; Close terminal pane; New terminal | "Open the diff viewer", "Pane: session", "Pane: right", "Toggle sidebar", "Toggle terminal panel" | rename | |
| Palette | Bellu-only features (no reference equivalent) | none | Go to Projects, Customize, Settings, Security Findings, Security BOM, Security Scanners; Panels (files, context, tasks, queue, worktrees, schedules, artifacts); Show jobs; Cycle turn summary; Tokens per second; Show script details; Go to error and request; Component gallery (hidden) | keep | Group "Bellu" at the end of the palette. No chords. |
| Slash | Slash aliases | `/sessions` (`/resume`, `/continue`), `/new`, `/clear`, `/open` (`/projects`), `/models`, `/agents`, `/mcps`, `/variants` (`/thinking`, `/effort`), `/connect` (`/login`, `/auth`), `/settings`, `/status`, `/update`, `/reload`, `/debug`, `/themes`, `/help`, `/exit` (`/quit`, `/q`), `/rename`, `/timeline`, `/find`, `/fork`, `/compact`, `/undo`, `/redo`, `/copy`, `/export`, `/editor`, `/skills`, `/worktrees`, `/cd`, `/diff`, `/stats`, `/terminal`, `/usage` | Slash list comes from Core commands; no local aliases for these | rename | Add TUI-local aliases (no new Core endpoint). Core commands keep priority on a name clash. |

## D. Help and which-key presentation

| Area | Item (action or UI element) | Reference TUI default | Bellu now | Change | Note |
|---|---|---|---|---|---|
| Help | Dialog | Title "Help", close label "esc/enter", one line: press the palette chord to see all actions and commands | Full list of all actions with keys | rename | Short help body with the palette chord. Full key list lives in the palette. |
| Help | Footer hint line under the composer | none (the prompt footer shows `shift+tab agents` and `ctrl+p commands` only) | `enter send  esc interrupt  ctrl+p commands  ctrl+x b sidebar  ctrl+x h help` | default off | Replace with the reference prompt footer (section F). |
| Which-key | When shown | Not drawn in the reference TUI source; panel toggles are `ctrl+alt+k` family and the prompt dims while the leader is pending | Panel opens as soon as the leader is armed and lists every leader entry (107) | default off | Design phase decides the panel look. Decision: shown on `ctrl+alt+k` or after the leader timeout elapses without a key; never truncates titles. |
| Which-key | Content | Default leader entries only | 107 leader entries with truncated titles | reorder | About 35 default leader entries after this spec. Titles are the short reference titles, so no truncation. |
| Which-key | Footer text "leader: waiting for key" | none | shown | default off | |

## E. Home screen

| Area | Item (action or UI element) | Reference TUI default | Bellu now | Change | Note |
|---|---|---|---|---|---|
| Home | Logo | Block logo, centered, Logo then update notice then prompt | Text logo "bellu code" with `▌` mark | rename | Keep Bellu's own logo art and name. |
| Home | Prompt width | max 75 columns, centered, vertically centered group | max 76 columns | match | Use 75. |
| Home | Placeholder | `Ask anything… "Fix a TODO in the codebase"`, rotating examples; shell mode `Run a command… "ls -la"` | "Type a message, / for commands, ! for shell" | rename | |
| Home | Session list on the home screen | none | Recent sessions block | default off | Reach sessions with `<leader>l` or `ctrl+o`. |
| Home | Project path row | none (the path is in the prompt footer or sidebar) | shown under the prompt | default off | |
| Home | Notices | Update notice (`/update to install vX` or `/exit restart to use vX`) under the logo | "No provider is connected", "Getting started" rows, "Starting session…" | rename | Keep as one sidebar-style onboarding in the footer; update notice under the logo. |
| Home | Footer line | Left: `⊙ N MCP` with `/mcps`, failed plugins; right: version; hidden below 44 columns or 14 rows | Version at the bottom | rename | Add the MCP count; right-aligned version. |
| Home | Agent, model, variant under the input | shown | shown | match | |
| Home | Prompt footer hints | `shift+tab agents` and `ctrl+p commands` when width is at least 44 | none | default off | Add. |

## F. Session screen

| Area | Item (action or UI element) | Reference TUI default | Bellu now | Change | Note |
|---|---|---|---|---|---|
| Session | Header line | none; the title is in the sidebar, the tab and the terminal title | "title · project · agent · model · NN%" | default off | Remove the header. |
| Session | Tab strip | On unless a terminal multiplexer is detected (mode `auto`); visible while at least one tab exists; horizontal; scope current directory; status icons | Mode `auto` shows the strip only with more than one tab; scope all; indicators numbers | rename | Match: visible with one tab; scope `directory`; indicators `status`. |
| Session | Tab layout settings | horizontal or vertical | top, bottom or side | rename | Bottom is dropped; side becomes vertical. |
| Session | Update banner row | none in the session (notice on Home and the Update command) | Row under the header with `alt+d dismiss` | default off | |
| Session | Timeline | Scrollbox with 2-column padding (1 below 44 columns); a one-line row under it shows "Loading session history…" or a jump-to-bottom control | Timeline fills the area | match | Add the jump-to-bottom row. |
| Session | Queued prompt dock | Above the composer while prompts are queued | Prompt dock rows | match | |
| Session | Composer top slot (subagents, shell, jobs, terminals tabs) | Picker opens with `down`; tabs in this order: subagents, shell, jobs, terminals; hint `esc close` | Job tabs row | reorder | Order and open key as the reference TUI. |
| Session | Find bar | Above the prompt | Above the prompt | match | |
| Session | Prompt | Agent · model provider variant line under the input; `esc interrupt` or `esc again to interrupt` while running | Same line (composer footer) plus `⏸ Interrupting…` row | rename | Use the reference interrupt wording. |
| Session | Prompt footer (status line) | Left: running subagents, scripts, images, videos, shells; goal status; right of it: context tokens and percent, cost; extras `% cache`, `$ sub`; when empty: `shift+tab agents  ctrl+p commands` | Status strip "agent · state · NN%" plus pending badge plus footer hints | rename | One line. |
| Session | Pending badges (`● N pending`) | none | status strip and sidebar session rows | default off | Pending permission or question shows as the reference prompt (dock), not as a badge. |
| Session | Turn footer under assistant message | `Agent · model · duration · N tok/s`, `· interrupted` | Turn_Footer with the same fields | match | `turn summary` basic stays; "detailed" and "off" modes stay as settings only. |
| Session | Scroll on send | `bottom` | `bottom` | match | |
| Session | Scrollbar | off | off | match | |
| Session | Sidebar rule | Auto: shown when terminal width minus vertical tabs is more than 120 columns; never in a subagent session; width 42 | Docked from 100 columns; width 32 (resizable) | move | Docked above 120 columns; 42 wide. Below that, `<leader>b` opens it as a side pane. |
| Session | Right pane | One of sidebar, panel, terminal | Sidebar and panels | match | |
| Session | Interrupt in subagent | `up` goes to parent | `<leader><` | move | |

## G. Sidebar, default-on and default-off elements, settings

| Area | Item (action or UI element) | Reference TUI default | Bellu now | Change | Note |
|---|---|---|---|---|---|
| Sidebar | Top | Session title (bold) | "Sessions" list with `▸` marker | rename | The session list leaves the sidebar. |
| Sidebar | Section 1 | "Context": `N tokens`, `N% used`, `N% cached` or `cold start · 0% cached`, `$X spent`, `$X subagents` | "Context": Usage, Tokens in and out, Cost | rename | |
| Sidebar | Section 2 | "Limit": `$X remaining` (only when the model has a limit) | none | keep | Show only when Core reports a limit. |
| Sidebar | Section 3 | "MCP": collapsible with `▼` or `▶` when more than 2 servers | "MCP" after Pinned and Projects | reorder | |
| Sidebar | Section 4 | "Todo": collapsible when more than 2 items; `(N remaining)` when collapsed | "Todos" | rename | |
| Sidebar | Changed files list | none (the diff viewer shows changes) | "Changed files" section | default off | Reach it through "Open diff viewer". |
| Sidebar | Pinned, Projects sections | none | present | default off | Pins only matter with tabs off (`pin/unpin` in the session list). |
| Sidebar | Footer | Getting-started box with `Connect provider /connect` until a provider exists; working directory with branch (`path:branch`) | Worktree rows | rename | |
| Sidebar | Section scroll | Own scroll area; footer fixed | scrolling with the wheel | match | |
| Default | Sidebar | `auto` | docked at 100 columns | move | See section F. |
| Default | Scrollbar | off | off | match | |
| Default | Thinking | `hide` | shown (`Thinking: true`) | default off | |
| Default | Verbosity | `low` | `medium` | default off | Set `low`. |
| Default | Tool grouping | `auto` | exploration groups on | match | |
| Default | Markdown | `rendered` | rendered | match | |
| Default | Timestamps | none in the transcript | off | match | Remove the toggle chord only. |
| Default | Tokens per second | on | on | match | |
| Default | Transcript images | off | on | default off | |
| Default | Animations | Settings dialog says off; palette and sidebar treat unset as on | on | keep | The reference TUI is inconsistent. Keep on. |
| Default | Diff layout | `auto` (by width) | `unified` | move | |
| Default | Diff tree, single patch | tree on, single off | tree on, single off | match | |
| Default | Diff wrapping | `word` | on | match | |
| Default | Large pastes | `compact` | compact | match | |
| Default | Editor context | on | on | match | |
| Default | Shortcut hints | on | n/a | rename | New setting "Shortcut hints" controls the prompt footer hints. |
| Default | Mouse | on | on | match | |
| Default | Scroll speed, acceleration | 3, off | 3, off | match | |
| Default | Notifications, sounds | off, off, volume 0.4 | Sound off, volume 0.5 | move | Volume 0.4. |
| Default | Terminal title | on | on | match | |
| Default | New session location | `launch` | `launch` | match | |
| Default | Permissions | `prompt` | prompt | match | |
| Default | Tabs mode, scope, layout, indicators | `auto`, `cwd`, `horizontal`, `status` | `auto`, `all`, `top`, `numbers` | move | See section F. |
| Default | Leader timeout | 2000 | 2000 | match | |
| Default | Theme | reference theme, color mode `system` | Bellu_Theme, mode `system` | keep | Bellu branding. |
| Settings | Settings dialog | "Settings" with search "Search settings"; categories Appearance, Session, Tabs, Diffs, Input, Alerts, Terminal, Debug; value cycles with left and right | Pages (General and others) under a Settings route | rename | Add the dialog; keep the Settings page route for Bellu-only pages. |

## H. Dialogs, titles and hints

| Area | Item (action or UI element) | Reference TUI default | Bellu now | Change | Note |
|---|---|---|---|---|---|
| Dialog | Footer format | `action key` pairs, such as `delete ctrl+d  rename ctrl+r  pin/unpin ctrl+f` | `key action` text, such as `enter open  ctrl+o pin` | rename | Reverse to `action key`. Drop `enter select  esc cancel` boilerplate. |
| Dialog | Sessions | "Sessions" | "Sessions" | match | Footer per row above. |
| Dialog | Models | "Select model", placeholder "Search models" | "Select model" | match | Footer: favorite and providers keys move (section B). |
| Dialog | Agents | "Select agent", placeholder "Search agents" | "Select agent" | match | |
| Dialog | Themes | "Themes", placeholder "Search themes" | Mode and theme groups in one dialog | rename | |
| Dialog | Status | "Status" | "Status", footer `up/down scroll  ctrl+r reload  esc close` | rename | |
| Dialog | Open session or project | "Open" in the reference TUI is the `ctrl+o` menu; placeholder "Search sessions and projects…" | "Open" | rename | Placeholder text. |
| Dialog | MCP | "MCP servers", placeholder "Search MCP servers" | "MCP servers" | match | |
| Dialog | Skills | "Skills" | "Skills" | match | |
| Dialog | Export | "Export session"; result "Session exported" | "Export session"; "Export result" | rename | |
| Dialog | Fork | "Fork session" | "Fork session" | match | |
| Dialog | Timeline | "Timeline" | "Jump to message" dialog | rename | |
| Dialog | Message actions | "Message Actions" | per-message menu | rename | |
| Dialog | Queued prompts | "Queued prompts" | panel only | rename | Add dialog. |
| Dialog | Rename | "Rename session", placeholder "Session title" | rename dialog | rename | |
| Dialog | Worktrees | "Worktrees"; name dialog "Name worktree" with placeholder "Worktree name" | "Workspaces", "New worktree" | rename | |
| Dialog | Connect | "Connect an integration" | provider dialog | rename | |
| Dialog | Stash | "Stash" | "Stash list" dialog | rename | |
| Dialog | Debug | "Debug", description "Share this when reporting an issue" | "Debug" | match | |
| Dialog | Permission | "Permission required" | approvals dialog | rename | |
| Dialog | Error | "Error" and "Stack trace" frames | "Error details" dialog | rename | |

## I. Toasts

| Area | Item (action or UI element) | Reference TUI default | Bellu now | Change | Note |
|---|---|---|---|---|---|
| Toast | Position and size | Top right, 1 row from the top, 2 columns from the right, at most 60 columns, left and right borders in the variant color | One row per toast, right aligned in a toast area | rename | Same placement. |
| Toast | Duration | 5000 ms default; 3000 for "Nothing to undo"; 30000 for in-progress messages; errors 5000 | 5000 ms; errors stay until dismissed | move | Errors expire at 5000 ms. |
| Toast | Close or action affordance | `x`, or `› label` when the toast has an action; hovered text turns bold | Bracketed buttons and `<leader>tab` | rename | |
| Toast | Variants | info, success, warning, error | info, success, error | match | Add warning. |
| Toast | Queue | Count of pending toasts shown | Several rows | rename | One toast at a time with a pending count. |
| Toast | Copy | "Copied to clipboard"; "Path copied to clipboard"; "Copied URL to clipboard" | "Copied to the clipboard", "Copied", "Copied transcript", "Copied session id", "Debug info copied", "Error copied" | rename | |
| Toast | Undo | "Nothing to undo" | "Nothing to undo: the session has no earlier message." | rename | |
| Toast | Fork | "Forked session" | "Forked session" | match | |
| Toast | Reload and restart | "Reloading configuration…" then "Configuration reloaded" | none | rename | |
| Toast | Failures | `Failed to <verb> <thing>` with the error message | `Could not <verb> ...` | rename | `Could not create the worktree: ...` becomes `Failed to create worktree: ...` and so on. |
| Toast | No session | "Open a session first" (warning) | "There is no session to open." | rename | |
| Toast | Thinking toggle | none | "Thinking: ..." | default off | |
| Toast | Selection hint | none | "Select a message first (alt+up, alt+down)." | default off | |
| Toast | Sign in | none | "Signed in to Bellu" | keep | Bellu-only. |
