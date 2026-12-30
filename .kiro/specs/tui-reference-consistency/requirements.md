# Requirements Document

## Introduction

The Bellu Code TUI (`bellu tui`, spec `bellu-code-tui`) has feature parity with the reference TUI but differs in look, default keys, wording and defaults. This feature makes the TUI consistent with the reference TUI in layout, shortcut keys, command palette, dialogs, toasts and defaults. Only Bellu branding stays different: the product name, the logo art, and the Bellu_Theme colors with the primary color `#FF4A23`.

Consistency has priority over the extra Bellu chords. A Bellu-only action that collides with, or has no counterpart in, the reference TUI loses its default chord and stays reachable from the Command_Palette.

The source of every requirement is the Changes_Table in `.kiro/specs/tui-reference-consistency/changes-table.md`. Acceptance criteria cite its rows as `§<section letter> <item>`, for example `§A <leader>t`. Sections: A leader key and leader sequences, B non-leader keys, C command palette, D help and which-key, E home screen, F session screen, G sidebar, defaults and settings, H dialogs, I toasts.

The feature adds no Core endpoint. Every Core call uses an operation in `api/openapi.json` that the TUI already uses.

The reference TUI is named only "the reference TUI" in every file of this spec and of the TUI_Scope. Requirement 13 and the Standing Rule below enforce this.

### Decisions recorded from the clarify phase

1. **Which_Key_Panel.** The reference TUI does not draw a panel while the leader is pending; it dims the prompt. The TUI keeps a Which_Key_Panel for discoverability, but it opens only on the which-key chord or after the leader timeout elapses with no second key, lists only default-bound entries, and never truncates titles (Requirement 6).
2. **`super+` chords.** Terminals rarely report the `super` modifier. Every action whose reference chord uses `super` also has a Command_Palette row (Requirement 1, criterion 9).
3. **Omitted features.** The TUI omits these reference features because Bellu Code has no equivalent or no Core data: View usage, Pair device, Restart service, debug panel, console, Release highlights, picture-in-picture video play and open (`<leader>p`, `<leader>o`), and Background blocking tools (`ctrl+b` global).
4. **Animations default** stays on although the reference TUI is inconsistent (§G Default Animations).
5. **Theme** stays Bellu_Theme with color mode `system` (§G Default Theme).

## Glossary

- **TUI**: The Bellu Code terminal user interface started by `bellu tui`.
- **Core**: The Bellu Code Go server that exposes the HTTP API under `/api`.
- **Reference_TUI**: The terminal coding-agent interface used as the consistency target. Referred to by this label or as "the reference TUI" only.
- **Changes_Table**: The file `.kiro/specs/tui-reference-consistency/changes-table.md`, the input of this spec.
- **Bellu_Theme**: The theme in `web/packages/ui/src/brand/themes/bellu.json`; primary color `#FF4A23`.
- **Leader_Key**: The prefix key that starts a leader sequence. Default `ctrl+x`.
- **Leader_Sequence**: The Leader_Key followed by one key, such as `<leader>n`.
- **Chord**: One key combination, such as `ctrl+p`.
- **Chord_List**: The ordered list of default chords of one action.
- **Command_Palette**: The searchable list of TUI actions opened by a shortcut.
- **Which_Key_Panel**: The overlay that lists the default-bound Leader_Sequence entries.
- **Which_Key_Chord**: The chord that opens the Which_Key_Panel, default `ctrl+alt+k`.
- **Bellu_Only_Action**: An action with no counterpart in the Reference_TUI (listed in §C "Bellu-only features" and the Bellu-only rows of §A and §B).
- **Migration_Note**: The list of dropped and moved default bindings, shown by the Help dialog and documented in the TUI documentation.
- **Deviation**: A recorded and intentional difference between the TUI and the Reference_TUI, with a reason (Requirement 13).
- **Deviations_List**: The section "Deviations" of this document and its machine-readable copy in the Keymap_Reference.
- **Keymap_Reference**: The machine-readable file `internal/tui/parity/keymap_ref.json` that lists every action with its reference Chord_List and its Bellu Chord_List.
- **Keymap_Check**: The command `go run ./tools/tuicheck keymap`.
- **Parity_Matrix**: `internal/tui/parity/matrix.json`, with `internal/tui/parity/REPORT.md` generated from it.
- **Slash_Alias**: A TUI-local `/name` that runs a Command_Palette action.
- **Core_Command**: A slash command that the Core returns from its command list.
- **Suggested_Group**: The first Command_Palette group, shown while the search field is empty.
- **Sidebar**: The right pane of the Session_View that shows session context.
- **Session_View**, **Home_View**, **Composer**, **Timeline**, **Dialog**, **Session_Tab**, **Diff_Viewer**, **Turn_Footer**, **Verbosity_Level**, **Forbidden_Term**, **TUI_Scope**: As defined in the spec `bellu-code-tui`.
- **Toast**: A short message shown at the top right of the screen.
- **Prompt_Footer**: The one-line status row under the Composer.
- **Settings_Dialog**: The Dialog titled "Settings" with the categories Appearance, Session, Tabs, Diffs, Input, Alerts, Terminal and Debug.
- **Forbidden_Check**: The command `go run ./tools/tuicheck forbidden`.

## Requirements

### Requirement 1: Default key sequences follow the reference TUI

**User Story:** As a user who knows the reference TUI, I want the same default keys in the Bellu TUI, so that I do not relearn shortcuts.

#### Acceptance Criteria

1. THE TUI SHALL use `ctrl+x` as the default Leader_Key (§A Leader key).
2. WHERE the user sets `leader.timeout` in the `tui` configuration, THE TUI SHALL wait that many milliseconds for the second key of a Leader_Sequence, and THE TUI SHALL use 2000 ms when the setting is absent (§A Leader timeout).
3. THE TUI SHALL bind each default Leader_Sequence to the action that the Changes_Table gives for it in §A rows `<leader>q`, `e`, `t`, `b`, `s`, `x`, `n`, `l`, `g`, `f`, `i`, `w`, `c`, `y`, `u`, `r`, `m`, `a`, `return`, `1` to `9` and `0`, `left`, `right`, `down`, `up`, `ctrl+z`, `O`, `W`, `R`, `<` and `~`, so that the default Leader_Sequence set equals the set listed there.
4. WHEN the user presses `<leader>q` and the prompt queue is not empty, THE TUI SHALL open the queued prompts dialog, and WHEN the prompt queue is empty, THE TUI SHALL exit (§A `<leader>q`).
5. THE TUI SHALL bind the actions of §A rows marked "move" to the new chords given in the Changes_Table, including: `<leader>g` jump to message, `<leader>f` find in session, `<leader>i` view media, `<leader>w` close tab, `<leader>y` copy last assistant message, `<leader>0` quick-switch slot 10, `<leader>left` and `<leader>right` pane focus, `<leader>down` select terminal, `<leader>up` close terminal pane, `<leader>t` toggle terminal pane.
6. THE TUI SHALL bind the global chords of §B Global: command palette `ctrl+p`, `ctrl+shift+p`, `super+k`; exit `ctrl+c`, `ctrl+d`; agent cycle `shift+tab`; variant cycle `ctrl+t`; recent model cycle `f2` and `shift+f2`; open menu `ctrl+o`; suspend `ctrl+z`; rename session `ctrl+r`.
7. WHEN the user presses `ctrl+c` and the Composer has text, THE TUI SHALL clear the Composer; WHEN the Composer is empty, THE TUI SHALL exit. WHEN the user presses `ctrl+d` and the Composer is empty, THE TUI SHALL exit; WHEN the Composer has text, THE TUI SHALL delete the character at the cursor (§B Global Exit, §B Prompt Delete character).
8. WHERE suspend is unavailable on the platform, THE TUI SHALL bind `ctrl+z` to input undo (§A `<leader>ctrl+z`, §B Prompt Undo).
9. WHERE a default chord uses the `super` modifier, THE TUI SHALL list the action in the Command_Palette so that the action is reachable without that chord (§A `<leader>]`, §B Session next and previous user message, §B Prompt Undo and Redo).
10. THE TUI SHALL bind the session-screen chords of §B Session: page `pageup`, `pagedown`, `ctrl+alt+b`, `ctrl+alt+f`; line `ctrl+alt+y`, `ctrl+alt+e`; half page `ctrl+alt+u`, `ctrl+alt+d`; first message `ctrl+g`, `home`, `alt+home`; last message `ctrl+alt+g`, `end`; last user message `alt+end`; next and previous user message `super+alt+]`, `super+alt+[`; tab next `ctrl+tab`, `alt+down`; tab previous `ctrl+shift+tab`, `alt+up`; reopen tab `ctrl+shift+t`; unread tabs `alt+shift+down`, `alt+shift+up`; tab select `ctrl+1` to `ctrl+0`; permission fullscreen `ctrl+f`.
11. WHILE the prompt cannot use the arrow key, THE TUI SHALL bind `down` to the subagent picker (child first), `up` to the parent session, and `right` and `left` to the next and previous child session (§B Session Subagent picker).
12. THE TUI SHALL bind the prompt-editing chords of §B Prompt, including: newline `shift+return`, `ctrl+return`, `alt+return`, `ctrl+j`; clear input `ctrl+c`; move `left`/`ctrl+b`, `right`/`ctrl+f`; line home and end `ctrl+a`, `ctrl+e`; visual line `alt+a`, `alt+e`; select variants of those chords; delete line `ctrl+shift+d`; delete to line end `ctrl+k`; delete to line start `ctrl+u`; delete character `ctrl+d`, `delete`, `shift+delete`; word motions `alt+f`, `alt+right`, `ctrl+right`, `alt+b`, `alt+left`, `ctrl+left`; delete word back `ctrl+w`, `ctrl+backspace`, `alt+backspace`; undo `ctrl+-`, `super+z`; redo `ctrl+.`, `super+shift+z`; select all `super+a`.
13. THE TUI SHALL bind the autocomplete chords of §B Autocomplete: previous `up`, `ctrl+p`; next `down`, `ctrl+n`; hide `escape`; select `return`; complete `tab`.
14. THE TUI SHALL bind the dialog chords of §B Dialogs: previous `up`, `ctrl+p`; next `down`, `ctrl+n`; page, home, end, submit, cancel as listed; session list delete `ctrl+d`, rename `ctrl+r`, pin `ctrl+f`, all projects `ctrl+a`; model list providers `ctrl+a`, favorite `ctrl+f`; MCP toggle `space`; workspaces new `ctrl+a`, move `ctrl+m`, delete `ctrl+d`, refresh `ctrl+r`; worktree name generate `tab`.
15. THE TUI SHALL bind the Diff_Viewer chords of §B Diff viewer: close `escape`, `q`; line `j`/`down`, `k`/`up`; page `pagedown`/`ctrl+f`, `pageup`/`ctrl+b`; half page `ctrl+d`, `ctrl+u`; start `gg`/`home`; end `shift+g`/`end`; hunk `]`, `[`; file `n`/`alt+down`, `p`/`alt+up`; file tree `b`; single patch `s`; source `d`; view `v`; full screen `f`; reviewed `m`; help `?`.
16. THE TUI SHALL spell the Enter key `return` in documentation, the Help dialog, the Which_Key_Panel and configuration (§A `<leader>return`, §B Prompt Submit).

### Requirement 2: Several default chords per action

**User Story:** As a user, I want an action to have the same alternative chords as in the reference TUI, so that either chord works.

#### Acceptance Criteria

1. THE TUI SHALL store the default binding of each action as a Chord_List with one or more chords (§B Global Command palette, §B Prompt Newline).
2. WHEN the user presses any chord in the Chord_List of an action in the active context, THE TUI SHALL run that action.
3. WHERE the user configures a keybinding for an action, THE TUI SHALL replace the whole default Chord_List of that action with the configured chords, and every default chord that is not configured SHALL be unbound for that action.
4. THE TUI SHALL accept a configured keybinding value that is a single chord string or a list of chord strings.
5. IF a chord appears in the Chord_Lists of two actions in the same context, THEN THE TUI SHALL report the conflict at startup, naming both actions and the chord, and SHALL keep the default for the later action, as in Requirement 12.5 of the spec `bellu-code-tui`.
6. THE TUI SHALL show every chord of a Chord_List in the Command_Palette row (up to 2 chords, separated by a comma), and the Help dialog SHALL list the full Chord_List.
7. **Amendment.** This requirement amends Requirement 12.3 of the spec `bellu-code-tui`, which says each listed action has exactly one default shortcut. From this spec on, an action may have several default chords. Requirement 12.4 of that spec stays valid and applies to the whole Chord_List as criterion 3 states.

### Requirement 3: Bellu-only features lose their default chords

**User Story:** As a user, I want the reference chords to mean what they mean in the reference TUI, so that Bellu-only features do not take common keys.

#### Acceptance Criteria

1. THE TUI SHALL keep a Command_Palette row for every Bellu_Only_Action and every action whose chord the Changes_Table marks "unbind" (§A rows marked unbind, §B rows marked unbind, §C Bellu-only features).
2. THE TUI SHALL give each action of criterion 1 an empty default Chord_List, except Copy selection `ctrl+shift+c` (§B Session Copy selection, "keep").
3. WHERE the user configures a chord for an action with an empty default Chord_List, THE TUI SHALL run the action on that chord.
4. THE TUI SHALL remove the following default fallbacks: paste `alt+v`; diff viewer page `space` and `b`; diff viewer file menu `.` and reload `r`; prompt buffer home and end `ctrl+home`, `ctrl+end`; prompt yank `alt+y` (§B Prompt Paste, §B Diff viewer, §B Prompt).
5. THE TUI SHALL publish a Migration_Note that lists each default binding that Requirement 1 or this requirement dropped or moved, with the old chord, the new chord (or "palette only") and the action title.
6. WHEN the user opens the Help dialog, THE TUI SHALL show the Migration_Note below the help text, and WHERE the user dismisses it, THE TUI SHALL keep it available from a Command_Palette row "Show migration note".
7. THE TUI SHALL document the Migration_Note in the TUI documentation page for key bindings.
8. WHEN a saved user keybinding overrides an action, THE TUI SHALL keep applying it after this change with no edit by the user.
9. IF a saved user keybinding for action A equals a new default chord of action B in the same context, THEN THE TUI SHALL keep the user binding for A, report the conflict at startup, and keep the default of B unbound until the user changes one of the two (the Requirement 2 criterion 5 rule with the user binding as the earlier one).

### Requirement 4: Command palette content and layout

**User Story:** As a user, I want the command palette to look and group like the reference TUI, so that I find commands in the same place.

#### Acceptance Criteria

1. THE Command_Palette SHALL have the title "Commands" and the search placeholder "Search commands", and SHALL NOT show the footer "enter run  esc cancel" (§C Dialog title and placeholder).
2. THE Command_Palette SHALL list only the actions marked for the palette in the Changes_Table, and SHALL hide scroll, line, page, message-navigation, input-editing, diff-internal and terminal-pane actions (§C Contents).
3. WHILE the search field is empty, THE Command_Palette SHALL show the Suggested_Group first, with these rows when their condition holds: "Switch session" (when sessions exist), "New session" (in a session), "Switch model", "Connect an integration" (when no provider is connected), "Open settings", "View status" (§C First group).
4. WHILE the search field is not empty, THE Command_Palette SHALL hide the Suggested_Group (§C First group).
5. THE Command_Palette SHALL order groups as Suggested, Session, Agent, Integration, System, Prompt, then VCS and plugin groups, then the Bellu group (§C Group order, §C Bellu-only features).
6. THE Command_Palette SHALL remove the groups Model, Theme, Timeline, View, App and Dialog (§C Group order).
7. WHILE the search field is not empty, THE Command_Palette SHALL show the group as a column and the title without a "Category:" prefix (§C Group shown while searching).
8. THE Command_Palette SHALL use the titles, and the order within each group, that §C gives for the Session, Tabs, Agent, Integration, System, Prompt, Session-view toggles and Diff and panes rows (§C Session through §C Diff and panes), including "Switch to tab N", "Connect an integration", "Switch theme", "Open docs", "Exit the app", "Open editor", "Toggle thinking blocks visibility" and "Open diff viewer".
9. THE Command_Palette SHALL remove the titles "Toggle timestamps", "Toggle tool detail", and the tab history rows from the palette (§C Session-view toggles, §C Tabs).
10. THE Command_Palette SHALL remove the "Composer:" prefix from every Prompt row (§C Prompt group).
11. THE Command_Palette SHALL hide a command that is not enabled, such as "Redo" without a reverted message and the tab rows while tabs are off (§C Disabled commands).
12. WHILE tabs are off, THE Command_Palette SHALL show the rows "Switch to session in quick slot N" (§C Tabs).
13. THE Command_Palette SHALL show a "Stash pop" row in the Prompt group (§A `<leader>Z`).
14. THE Command_Palette SHALL put all Bellu_Only_Action rows in one group "Bellu" at the end (§C Bellu-only features).
15. THE Command_Palette SHALL append one row for each setting of the Settings_Dialog, and WHEN the user selects a settings row, THE TUI SHALL open the Settings_Dialog on that setting (§C Settings rows).
16. THE Command_Palette SHALL omit the rows "View usage", "Pair device", "Restart service", "Show release highlights", "Toggle debug panel" and "Toggle console" (§C Agent group, §C System group).
17. THE Command_Palette SHALL change the title of a toggle row between "Enable ..." and "Disable ..." following the current state (§C System group).

### Requirement 5: Slash aliases for palette commands

**User Story:** As a user, I want the same slash commands as in the reference TUI, so that I type the commands I already know.

#### Acceptance Criteria

1. THE TUI SHALL provide the Slash_Aliases listed in §C Slash, each running the matching Command_Palette action: `/sessions` (`/resume`, `/continue`), `/new`, `/clear`, `/open` (`/projects`), `/models`, `/agents`, `/mcps`, `/variants` (`/thinking`, `/effort`), `/connect` (`/login`, `/auth`), `/settings`, `/status`, `/update`, `/reload`, `/debug`, `/themes`, `/help`, `/exit` (`/quit`, `/q`), `/rename`, `/timeline`, `/find`, `/fork`, `/compact`, `/undo`, `/redo`, `/copy`, `/export`, `/editor`, `/skills`, `/worktrees`, `/cd`, `/diff`, `/stats`, `/terminal`.
2. THE TUI SHALL implement Slash_Aliases in the TUI process and SHALL NOT add a Core endpoint.
3. IF a Core_Command has the same name as a Slash_Alias, THEN THE TUI SHALL run the Core_Command and SHALL show the Core_Command in the autocomplete list in place of the alias.
4. WHEN the user types `/` in the Composer, THE TUI SHALL list the Slash_Aliases together with the Core_Commands in the autocomplete list.
5. THE TUI SHALL omit the alias `/usage` because the TUI omits the View usage action (Decision 3).

### Requirement 6: Help dialog and which-key behavior

**User Story:** As a user, I want help and leader feedback to behave like the reference TUI, so that the pending leader state is clear without clutter.

#### Acceptance Criteria

1. THE Help dialog SHALL have the title "Help", the close label "esc/enter", and a body that tells the user to press the Command_Palette chord to see all actions and commands (§D Help Dialog).
2. THE Help dialog SHALL show the Migration_Note (Requirement 3, criterion 6).
3. THE Composer SHALL show dimmed text while a Leader_Sequence is pending (§A Pending state).
4. WHILE a Leader_Sequence is pending, THE TUI SHALL swallow a key that matches no Leader_Sequence, SHALL NOT insert that key into the Composer, and SHALL end the pending state (§A Pending state).
5. WHEN the user presses `esc` while a Leader_Sequence is pending, THE TUI SHALL cancel the pending state, and WHEN the user presses `backspace`, THE TUI SHALL remove the last key of the pending sequence (§A Pending state).
6. THE TUI SHALL NOT show the text "leader: waiting for key" (§D Which-key footer text).
7. WHEN the user presses the Which_Key_Chord, THE TUI SHALL toggle the Which_Key_Panel (§B Which-key).
8. WHEN the leader timeout elapses while a Leader_Sequence is pending and no second key arrived, THE TUI SHALL open the Which_Key_Panel and keep the pending state until the next key or `esc` (§D Which-key When shown, decision 1).
9. THE Which_Key_Panel SHALL list only entries that have a default Leader_Sequence or a user-configured Leader_Sequence (§D Which-key Content).
10. THE Which_Key_Panel SHALL show the full title of each entry, using the short reference titles of Requirement 4, so that no title is truncated at any terminal size of at least 60 columns by 16 rows (§D Which-key Content).
11. THE TUI SHALL bind the which-key layout toggle to `ctrl+alt+shift+k` and the pending-preview toggle to `ctrl+alt+shift+p` (§B Which-key).

### Requirement 7: Home screen layout and wording

**User Story:** As a user, I want the home screen to match the reference TUI, so that starting a session feels the same.

#### Acceptance Criteria

1. THE Home_View SHALL arrange, centered and vertically as one group, the Bellu logo, then the update notice (when one exists), then the Composer (§E Logo).
2. THE Home_View SHALL keep the Bellu logo art and the product name "Bellu Code" (§E Logo, Deviation D1).
3. THE Home_View SHALL limit the Composer width to 75 columns (§E Prompt width).
4. THE Composer on the Home_View SHALL show the placeholder `Ask anything… "Fix a TODO in the codebase"` with rotating example texts, and in shell mode `Run a command… "ls -la"` (§E Placeholder).
5. THE Home_View SHALL NOT show the recent sessions block or the project path row (§E Session list, §E Project path row).
6. WHEN a newer Core version exists, THE Home_View SHALL show under the logo the text `/update to install vX`, or `/exit restart to use vX` after the update was installed (§E Notices).
7. WHERE no provider is connected, THE Home_View SHALL show the onboarding hint `Connect provider /connect` in the footer area, and SHALL NOT show the "Getting started" rows or the text "Starting session…" (§E Notices).
8. WHILE the terminal is at least 44 columns wide and 14 rows high, THE Home_View SHALL show a footer line with the MCP count (`⊙ N MCP` with `/mcps`), the failed-plugin count when above zero, and the version right-aligned (§E Footer line).
9. WHILE the terminal is below 44 columns or below 14 rows, THE Home_View SHALL hide the footer line (§E Footer line).
10. WHILE the terminal is at least 44 columns wide and the setting "Shortcut hints" is on, THE Home_View SHALL show `shift+tab agents` and `ctrl+p commands` in the Prompt_Footer (§E Prompt footer hints, §G Default Shortcut hints).
11. THE Home_View SHALL show the agent, model and variant under the Composer (§E Agent, model, variant).

### Requirement 8: Session screen layout

**User Story:** As a user, I want the session screen to match the reference TUI, so that I find status and controls in the same places.

#### Acceptance Criteria

1. THE Session_View SHALL NOT show the header line "title · project · agent · model · NN%" (§F Header line).
2. THE Session_View SHALL NOT show the update banner row (§F Update banner row).
3. WHILE tab mode is `auto` and no terminal multiplexer is detected, THE Session_View SHALL show the tab strip when at least one Session_Tab exists, including when only one exists (§F Tab strip).
4. THE TUI SHALL default the tab scope to `directory`, the indicators to `status`, and the layout to `horizontal`, and SHALL accept the layout values `horizontal` and `vertical` in place of `top`, `bottom` and `side`, where `side` is read as `vertical` and `bottom` is read as `horizontal` (§F Tab layout settings, §G Default Tabs).
5. THE Session_View SHALL pad the Timeline by 2 columns on each side, and by 1 column while the terminal is below 44 columns (§F Timeline).
6. WHILE session history is loading, THE Session_View SHALL show a row under the Timeline with the text "Loading session history…", and WHILE the Timeline is scrolled away from the end, THE Session_View SHALL show a jump-to-bottom control in that row (§F Timeline).
7. THE Composer top slot SHALL list the tabs in the order subagents, shell, jobs, terminals, open the picker with `down`, and show the hint `esc close` (§F Composer top slot).
8. WHILE the agent is running, THE Prompt_Footer SHALL show `esc interrupt`, and after the first `esc` press it SHALL show `esc again to interrupt`; THE TUI SHALL NOT show the `⏸ Interrupting…` row (§F Prompt).
9. THE Prompt_Footer SHALL be one line with, on the left: running subagents, scripts, images, videos and shells, and the goal status; and on the right of those: context tokens with percent, cost, `% cache` and `$ sub` extras (§F Prompt footer).
10. WHEN nothing is shown on the left or right of the Prompt_Footer and the setting "Shortcut hints" is on, THE Prompt_Footer SHALL show `shift+tab agents  ctrl+p commands` (§F Prompt footer).
11. THE Session_View SHALL NOT show the `● N pending` badge in the status strip or in the Sidebar, and SHALL show a pending permission or question as the permission or question dock above the Composer (§F Pending badges).
12. THE Session_View SHALL NOT show the footer hint line `enter send  esc interrupt  ctrl+p commands  ctrl+x b sidebar  ctrl+x h help` (§D Footer hint line).
13. WHILE the Sidebar setting is `auto`, THE Session_View SHALL dock the Sidebar when the terminal width, minus the width of vertical tabs, is more than 120 columns (§F Sidebar rule).
14. THE Sidebar SHALL be 42 columns wide (§F Sidebar rule).
15. WHILE the open session is a subagent session, THE Session_View SHALL NOT show the Sidebar (§F Sidebar rule).
16. WHILE the terminal is 120 columns wide or less, WHEN the user presses `<leader>b`, THE Session_View SHALL open the Sidebar as a side pane, and WHEN the user presses `<leader>b` again, THE Session_View SHALL close the pane (§F Sidebar rule).
17. THE Session_View SHALL keep the queued prompt dock above the Composer, the Find_Bar above the prompt, the Turn_Footer fields, scroll on send `bottom`, and the Scrollbar off by default (§F Queued prompt dock, Find bar, Turn footer, Scroll on send, Scrollbar).
18. THE Session_View SHALL show one right pane at a time: the Sidebar, a panel or a terminal (§F Right pane).

### Requirement 9: Sidebar sections

**User Story:** As a user, I want the sidebar to hold the same sections as the reference TUI, so that session context is in one predictable place.

#### Acceptance Criteria

1. THE Sidebar SHALL show the session title in bold at the top (§G Sidebar Top).
2. THE Sidebar SHALL show the sections in this order: "Context", "Limit", "MCP", "Todo", then the footer (§G Sidebar Section 1 to 4, Footer).
3. THE "Context" section SHALL show `N tokens`, `N% used`, `N% cached` (or `cold start · 0% cached`), `$X spent` and `$X subagents` (§G Section 1).
4. WHERE the Core reports a spending limit for the model, THE Sidebar SHALL show the "Limit" section with `$X remaining`, and otherwise THE Sidebar SHALL NOT show the section (§G Section 2).
5. THE "MCP" section SHALL be collapsible with `▼` and `▶` markers when more than 2 servers exist (§G Section 3).
6. THE "Todo" section SHALL be collapsible when more than 2 items exist and SHALL show `(N remaining)` while collapsed (§G Section 4).
7. THE Sidebar SHALL show in a fixed footer the working directory with the branch as `path:branch`, and, until a provider exists, a box with `Connect provider /connect` (§G Footer).
8. THE Sidebar SHALL scroll its sections in their own area while the footer stays fixed (§G Section scroll).
9. THE Sidebar SHALL NOT show the sections "Sessions", "Changed files", "Pinned", "Projects" or the worktree rows (§G Sidebar Top, Changed files list, Pinned and Projects, Footer).
10. THE TUI SHALL keep the data of the removed sections reachable: sessions through the "Switch session" row, pins through the pin key of the session list dialog, projects through the "Open session or project" row, changed files through the "Open diff viewer" row, worktrees through "Manage workspaces" (§G Sidebar rows marked default off).

### Requirement 10: Default values and Settings dialog

**User Story:** As a user, I want the same defaults as the reference TUI, so that a fresh install behaves the same.

#### Acceptance Criteria

1. THE TUI SHALL use these defaults when the user has not set the value: sidebar `auto`; scrollbar off; thinking `hide`; Verbosity_Level `low`; tool grouping `auto`; markdown `rendered`; timestamps off; tokens per second on; transcript images off; animations on; diff layout `auto` (chosen by width); diff tree on; single patch off; diff wrapping `word`; large pastes `compact`; editor context on; shortcut hints on; mouse on; scroll speed 3; scroll acceleration off; notifications off; sounds off; sound volume 0.4; terminal title on; new session location `launch`; permissions `prompt`; tab mode `auto`; tab scope `directory`; tab layout `horizontal`; tab indicators `status`; leader timeout 2000 ms; theme Bellu_Theme with color mode `system` (§G Default rows).
2. THE TUI SHALL accept the new settings "Shortcut hints" and `leader.timeout` in the `tui` configuration, and Requirement 15.7 of the spec `bellu-code-tui` applies to their values.
3. WHEN the diff layout is `auto`, THE TUI SHALL use the split layout when the diff area is at least 120 columns wide and the unified layout otherwise (§G Default Diff layout).
4. WHEN the user opens the Settings_Dialog, THE TUI SHALL show the title "Settings", the search placeholder "Search settings", and the categories Appearance, Session, Tabs, Diffs, Input, Alerts, Terminal and Debug (§G Settings).
5. WHEN the user presses `left` or `right` on a setting row, THE Settings_Dialog SHALL cycle the value and write the change as Requirement 15.1 of the spec `bellu-code-tui` describes.
6. THE Settings_Dialog SHALL contain an entry for each of thinking, verbosity, transcript images, diff layout, attention volume and animations (§G Default Thinking, Verbosity, Transcript images, Diff layout, Notifications, Animations).
7. THE TUI SHALL keep the Settings page route for Bellu-only pages (§G Settings).
8. THE TUI SHALL remove the single-key session toggles `alt+e`, `alt+s`, `alt+w`, `alt+c`, `alt+x`, `alt+l`, `alt+,`, `alt+.`, `alt+/`, `alt+\` and the terminal-pane `alt+` chords, and each remaining action SHALL stay available from the Command_Palette or the Settings_Dialog (§B Session).

### Requirement 11: Dialog titles, footers and hints

**User Story:** As a user, I want dialogs to carry the same titles and key hints as the reference TUI, so that I read them the same way.

#### Acceptance Criteria

1. THE TUI SHALL show a Dialog footer as pairs `action key` separated by two spaces, such as `delete ctrl+d  rename ctrl+r  pin/unpin ctrl+f`, and SHALL NOT show the boilerplate `enter select  esc cancel` (§H Footer format).
2. THE TUI SHALL use the dialog titles and placeholders of §H: "Sessions", "Select model" and "Search models", "Select agent" and "Search agents", "Themes" and "Search themes", "Status", "MCP servers" and "Search MCP servers", "Skills", "Export session", "Fork session", "Timeline", "Message Actions", "Queued prompts", "Rename session" and "Session title", "Worktrees", "Name worktree" and "Worktree name", "Connect an integration", "Stash", "Debug", "Permission required", "Error" and "Stack trace".
3. THE Open session or project Dialog SHALL show the placeholder "Search sessions and projects…" (§H Open session or project).
4. THE Export Dialog SHALL show the result text "Session exported" (§H Export).
5. THE Debug Dialog SHALL show the description "Share this when reporting an issue" (§H Debug).
6. THE Themes Dialog SHALL list themes in one list under the title "Themes", and the color mode SHALL be set by the rows "Switch to light or dark mode" and "Lock or unlock theme mode" (§H Themes).
7. THE Status Dialog footer SHALL list the actions scroll, reload and close with their keys in the format of criterion 1 (§H Status).
8. THE session list Dialog SHALL bind delete `ctrl+d`, rename `ctrl+r`, pin or unpin `ctrl+f`, and all projects `ctrl+a` (§B Dialogs Session list).
9. THE model list Dialog SHALL bind providers `ctrl+a` and favorite `ctrl+f`, and SHALL NOT bind effort; the effort choice SHALL be available as the row "Switch model variant" (§B Dialogs Model list).
10. THE MCP list Dialog SHALL toggle connect and disconnect with `space` (§B Dialogs MCP list toggle).
11. THE workspaces Dialog SHALL bind new `ctrl+a`, move `ctrl+m`, delete `ctrl+d`, refresh `ctrl+r` (§B Dialogs Workspaces).
12. THE TUI SHALL provide the "Queued prompts" Dialog with undo `ctrl+u` and delete `ctrl+d` (§B Session Queued prompt, §H Queued prompts).
13. THE Open session or project action SHALL be bound to `ctrl+o` (§B Global Open menu).

### Requirement 12: Toast wording, placement and expiry

**User Story:** As a user, I want notifications to look and read like the reference TUI, so that feedback is familiar.

#### Acceptance Criteria

1. THE TUI SHALL draw a Toast at the top right, 1 row from the top and 2 columns from the right, at most 60 columns wide, with left and right borders in the variant color (§I Position and size).
2. THE TUI SHALL show one Toast at a time and show the count of pending Toasts (§I Queue).
3. THE TUI SHALL remove a Toast after 5000 ms, a "Nothing to undo" Toast after 3000 ms, and an in-progress Toast after 30000 ms, and error Toasts SHALL expire after 5000 ms and SHALL NOT stay until dismissed (§I Duration). This amends Requirement 13.8 of the spec `bellu-code-tui`.
4. THE TUI SHALL support the Toast variants info, success, warning and error, using the Bellu_Theme tokens `info`, `success`, `warning` and `error` (§I Variants).
5. THE Toast SHALL show `x` as the close affordance, or `› <label>` when the Toast has an action, and SHALL render hovered text in bold (§I Close or action affordance).
6. THE TUI SHALL use these Toast texts: "Copied to clipboard", "Path copied to clipboard", "Copied URL to clipboard", "Nothing to undo", "Forked session", "Reloading configuration…", "Configuration reloaded", "Open a session first" (warning) (§I Copy, Undo, Fork, Reload and restart, No session).
7. THE TUI SHALL phrase a failure Toast as `Failed to <verb> <thing>: <error message>`, such as `Failed to create worktree: <error message>` (§I Failures).
8. THE TUI SHALL NOT show Toasts for the thinking toggle or the selection hint (§I Thinking toggle, Selection hint).
9. THE TUI SHALL keep the Toast "Signed in to Bellu" (§I Sign in, Deviation D6).
10. THE Toast action SHALL be reachable by click, and the TUI SHALL NOT bind a default chord to it (§A `<leader>tab`).

### Requirement 13: Branding boundary and forbidden name

**User Story:** As the product owner, I want only the Bellu branding to differ from the reference TUI and the reference name to appear nowhere, so that the product is consistent and carries its own name.

#### Acceptance Criteria

1. THE TUI SHALL keep the product name "Bellu Code", the Bellu logo art, the Bellu_Theme colors and the primary color `#FF4A23` (Deviations D1 to D3).
2. THE TUI SHALL differ from the Reference_TUI in no other visible respect unless the difference is recorded in the Deviations_List with a reason.
3. THE Deviations_List SHALL be the section "Deviations" of this document, and each entry SHALL have an id, the area, the Bellu behavior and the reason.
4. WHEN a difference from the Reference_TUI is added to the TUI, THE change SHALL add a Deviations_List entry in the same change.
5. THE TUI_Scope and every file of this spec SHALL contain no Forbidden_Term in file content, file name, directory name, identifier, configuration key, environment variable, flag, theme id, user-facing string, test name, fixture, golden frame, log message or comment, and SHALL name the Reference_TUI only as "the reference TUI".
6. IF the Forbidden_Check finds a Forbidden_Term in the TUI_Scope or in `.kiro/specs/tui-reference-consistency`, THEN THE Forbidden_Check SHALL exit with a non-zero status and print each file and line, without printing the matched text.
7. THE Forbidden_Check SHALL scan `internal/tui/parity/keymap_ref.json`, its tests and the documentation pages that this spec adds.
8. THE TUI SHALL add no Core endpoint.

### Requirement 14: Parity evidence

**User Story:** As a maintainer, I want a machine-checked list of reference chords against Bellu chords, so that drift is caught.

#### Acceptance Criteria

1. THE Keymap_Reference SHALL be a JSON file at `internal/tui/parity/keymap_ref.json` that lists, for every action, its id, context, title, reference Chord_List, Bellu Chord_List and, where they differ, the id of a Deviation.
2. THE Keymap_Check SHALL compare the Keymap_Reference with the default bindings of `internal/tui/keys` and the Command_Palette titles.
3. IF the Bellu Chord_List of an action differs from its reference Chord_List and the entry has no Deviation id, THEN THE Keymap_Check SHALL exit with a non-zero status and print the action id, both lists and the context.
4. IF a Deviation id in the Keymap_Reference has no entry in the Deviations_List, or a Deviations_List entry is not used, THEN THE Keymap_Check SHALL exit with a non-zero status and name the id.
5. IF an action in `internal/tui/keys` has no entry in the Keymap_Reference, or an entry has no action, THEN THE Keymap_Check SHALL exit with a non-zero status and name the action id.
6. THE Keymap_Check SHALL exit with status 0 when all checks pass.
7. THE TUI SHALL regenerate the Parity_Matrix and `REPORT.md` (`go run ./tools/tuicheck parity --report`) so that each Changes_Table section A to I is mapped to a requirement of this spec, and the parity check SHALL pass.
8. THE CI workflow SHALL run the Keymap_Check, the parity check and the Forbidden_Check in full mode whenever a TUI_Scope path changes.

### Requirement 15: Tests

**User Story:** As a maintainer, I want tests that lock the new behavior, so that the TUI stays consistent.

#### Acceptance Criteria

1. THE TUI test suite SHALL include key-resolution tests that, for each action, press every default chord in its context and check that the action runs, and that a user override replaces the whole Chord_List (Requirements 1 and 2).
2. THE TUI test suite SHALL include a property test: FOR ALL actions, a user override with chord list L leaves exactly the chords of L bound to the action (Requirement 2, criterion 3).
3. THE TUI test suite SHALL update the golden frames of the Home_View, the Session_View, the Sidebar, the Command_Palette, the Help dialog, the Which_Key_Panel, the Settings_Dialog, the dialogs of Requirement 11 and the Toasts of Requirement 12, at 60 by 16, 80 by 24 and 140 by 40.
4. THE test `cmd/bellu/tui_keys_shadow_test.go` SHALL be extended so that it also fails WHEN a default chord of any context is shadowed by a chord of a context that has priority, including the new non-leader chords, the Chord_Lists with several chords, and the `tab`, `down`, `up`, `left`, `right` chords of the prompt and the autocomplete.
5. THE TUI test suite SHALL check the sidebar rule: not docked at 120 columns, docked at 121 columns, never in a subagent session, width 42.
6. THE TUI test suite SHALL check that a pending leader dims the prompt, swallows an unmatched key, handles `esc` and `backspace`, and opens the Which_Key_Panel on the Which_Key_Chord and after the timeout.
7. THE TUI test suite SHALL check that every saved user override from the old default set still resolves after the change (Requirement 3, criterion 8).
8. THE Forbidden_Check SHALL stay green for the TUI_Scope after all changes of this spec.

### Requirement 16: Mouse behavior follows the reference TUI per page

**User Story:** As a user who knows the reference TUI, I want the same mouse actions on each page, so that clicking, selecting and scrolling work as I expect.

Bellu keeps Bubble Tea v2, which reports the same terminal mouse input (click, release, motion, wheel). The setting "mouse" defaults to on (Requirement 10, criterion 1).

#### Acceptance Criteria

1. WHILE the setting "mouse" is on, WHEN the user clicks a clickable element (link, Toast action, Session_Tab, dialog row, Sidebar section title, queued prompt row), THE TUI SHALL run the action that the reference TUI runs for that element on the same page.
2. WHEN the user drags over Timeline text, THE TUI SHALL highlight the selected range, and WHEN the user releases the button, THE TUI SHALL copy the selection and show the Toast "Copied to clipboard".
3. WHEN the user turns the mouse wheel over the Timeline, a Dialog list or the Sidebar, THE TUI SHALL scroll that area by the "scroll speed" setting (default 3 lines).
4. WHEN the user clicks a Session_Tab, THE TUI SHALL switch to that tab.
5. WHEN the user clicks the title of a collapsible Sidebar section, THE TUI SHALL collapse or expand that section (Requirement 9, criteria 5 and 6).
6. WHEN the user drags the resize handle of a right pane, THE TUI SHALL resize the pane within the reference limits and keep the width until the pane closes.
7. WHEN the user clicks a row of a Dialog list, THE TUI SHALL select that row and run its default action.
8. WHILE the setting "mouse" is off, THE TUI SHALL ignore mouse input and leave terminal-native selection available.

## Deviations

| Id | Area | Bellu behavior | Reason |
|---|---|---|---|
| D1 | Branding | Product name "Bellu Code" and Bellu logo art | Brand |
| D2 | Theme | Bellu_Theme palettes (§G Default Theme) | Brand |
| D3 | Color | Primary color `#FF4A23` | Brand |
| D4 | Animations default | Animations on by default; the reference TUI is inconsistent between its dialog and its palette (§G Default Animations) | Reference behavior is ambiguous, keep Bellu's current default |
| D5 | Copy selection | `ctrl+shift+c` stays the default chord (§B Session Copy selection) | Terminal convention; takes no reference chord |
| D6 | Sign in toast | "Signed in to Bellu" (§I Sign in) | Bellu-only feature |
| D7 | Bellu group | Command_Palette group "Bellu" with Bellu_Only_Actions, no chords (§C Bellu-only features) | Bellu features without reference counterpart |
| D8 | Settings page | The Settings page route stays beside the Settings_Dialog (§G Settings) | Bellu-only settings pages |
| D9 | Which_Key_Panel | Panel shown on the Which_Key_Chord and after the leader timeout; the reference TUI does not draw one (§D Which-key) | Discoverability; recorded decision 1 |
| D10 | Limit section | "Limit" section only when the Core reports a limit (§G Section 2) | Data availability |
| D11 | Super chords | `super+` chords plus a Command_Palette row (§A `<leader>]`, §B Prompt) | Terminals rarely report `super` |
| D12 | Omitted features | View usage, Pair device, Restart service, debug panel, console, Release highlights, picture-in-picture video keys, Background blocking tools key | No Bellu feature or no Core data |
| D13 | Slash alias priority | Core_Commands win on a name clash with a Slash_Alias (§C Slash) | Core commands stay authoritative |
| D14 | Undo fallback | `ctrl+z` is input undo where suspend is unavailable (§A `<leader>ctrl+z`) | Windows has no suspend |
| D15 | Tab layout values | `bottom` is read as `horizontal` and `side` as `vertical` for saved configuration (§F Tab layout settings) | Existing saved settings keep working |
| D16 | Migration | Migration_Note in the Help dialog; saved user keybindings stay valid | Existing users |
| D19 | Close tab | `alt+w` also closes the Session_Tab, next to `<leader>w` | A one-key chord to close a tab |
| D18 | Sidebar navigation | `alt+1` new session, `alt+2` Findings, `alt+3` Scanners, `alt+4` BOM and `alt+5` Customize, shown on the sidebar rows | Bellu sidebar navigation from the keyboard |
| D17 | Sidebar toggle | `ctrl+s` also shows or hides the sidebar, next to `<leader>b` | A one-key chord, shown under the composer |

## Standing Rule for Every Task

The name of the reference TUI (its product name, in any casing, spacing, hyphen or underscore variant) must not appear anywhere in code or documents written for this feature. This applies to every task of this spec and covers source files, identifiers, package and directory names, file names, comments, strings, log messages, configuration keys, environment variables, flags, theme ids, fixtures, golden frames, test names, documentation, the Keymap_Reference, the Changes_Table, commit-visible assets and release files.

- Refer to it only as "the reference TUI" or by function.
- When adapting an idea or file from another source, rename every identifier and string before committing.
- A task is not complete until `go run ./tools/tuicheck forbidden --mode=fast` exits 0 for the files it touched.
- A task that changes a default chord is not complete until `go run ./tools/tuicheck keymap` exits 0.
- Requirements: 13.5, 13.6, 14.3
