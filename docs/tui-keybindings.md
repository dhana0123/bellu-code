# Bellu Code TUI keybindings

This page is generated from the default table in `internal/tui/keys`
(`go test ./internal/tui/keys -run TestDocUpToDate -update-doc`).

`<leader>` is `ctrl+x`. Every chord in a list runs the action. A user binding in the
configuration replaces the whole list of that action. An action without a default
chord is reachable from the command palette and can still be bound by the user.

## Default keybindings

| Action | Id | Context | Chords |
|---|---|---|---|
| Leader key | `app.leader` | global | `ctrl+x` |
| Command palette | `app.palette` | global | `ctrl+p`, `ctrl+shift+p`, `super+k` |
| Submit prompt | `composer.submit` | global | `return` |
| Insert newline | `composer.newline` | global | `shift+return`, `ctrl+return`, `alt+return`, `ctrl+j` |
| Agent cycle | `agent.next` | global | `shift+tab` |
| Agent cycle reverse | `agent.prev` | global | palette only |
| Previous prompt | `composer.history_prev` | global | `up` |
| Next prompt | `composer.history_next` | global | `down` |
| Interrupt | `session.interrupt` | session | `esc` |
| Cancel dialog | `dialog.cancel` | dialog | `esc` |
| Page up | `timeline.page_up` | session | `pgup`, `ctrl+alt+b` |
| Page down | `timeline.page_down` | session | `pgdn`, `ctrl+alt+f` |
| Half page up | `timeline.half_page_up` | session | `ctrl+alt+u` |
| Half page down | `timeline.half_page_down` | session | `ctrl+alt+d` |
| First message | `timeline.first` | session | `ctrl+g`, `home`, `alt+home` |
| Last message | `timeline.last` | session | `ctrl+alt+g`, `end` |
| New session | `session.new` | global | `<leader>n`, `alt+1` |
| Switch session | `session.list` | global | `<leader>l` |
| Switch model | `model.list` | global | `<leader>m` |
| Switch agent | `agent.list` | global | `<leader>a` |
| Model cycle | `model.cycle_recent` | global | `f2` |
| Model cycle reverse | `model.cycle_recent_reverse` | global | `shift+f2` |
| Switch theme | `theme.list` | global | palette only |
| View status | `app.status` | global | `<leader>s` |
| Help | `app.help` | global | palette only |
| Undo previous message | `session.undo` | session | `<leader>u` |
| Redo | `session.redo` | session | `<leader>r` |
| Compact session | `session.compact` | session | `<leader>c` |
| Export session transcript | `session.export` | session | `<leader>x` |
| Open editor | `composer.editor` | global | `<leader>e` |
| Show or hide sidebar | `app.sidebar.toggle` | session, home | `ctrl+s`, `<leader>b` |
| Go home | `app.home` | global | palette only |
| Search | `app.search` | global | palette only |
| Toggle thinking blocks visibility | `view.toggle_thinking` | session | palette only |
| Toggle tool detail | `view.toggle_tool_detail` | session | palette only |
| Toggle timestamps | `view.toggle_timestamps` | session | palette only |
| Exit the app | `app.exit` | global | `ctrl+c`, `ctrl+d`, `<leader>q` |
| Copy selection | `app.copy` | global | `ctrl+shift+c` |
| Go to Projects | `nav.projects` | global | palette only |
| Go to Customize | `nav.customize` | global | `alt+5` |
| Open settings | `nav.settings` | global | palette only |
| Go to Security Findings | `nav.security_findings` | global | `alt+2` |
| Go to Security BOM | `nav.security_bom` | global | `alt+4` |
| Go to Security Scanners | `nav.security_scanners` | global | `alt+3` |
| Panel: changed files and diffs | `panel.changes` | session | palette only |
| Panel: files | `panel.files` | session | palette only |
| Panel: context and token statistics | `panel.context` | session | palette only |
| Panel: background tasks | `panel.tasks` | session | palette only |
| View queued prompts | `panel.queue` | session | palette only |
| Panel: worktrees | `panel.worktrees` | session | palette only |
| Panel: schedules | `panel.schedules` | session | palette only |
| Panel: artifacts | `panel.artifacts` | session | palette only |
| Panel: terminal | `panel.terminal` | session | palette only |
| Close terminal panel | `panel.terminal_close` | dialog | `ctrl+]` |
| Find in session | `find.open` | session | `<leader>f`, `super+f` |
| Jump to message | `timeline.jump_message` | session | `<leader>g` |
| Next user message | `timeline.next_user_message` | session | `super+alt+]` |
| Previous user message | `timeline.prev_user_message` | session | `super+alt+[` |
| Scroll up one line | `timeline.line_up` | session | `ctrl+alt+y` |
| Scroll down one line | `timeline.line_down` | session | `ctrl+alt+e` |
| Favorite cycle | `model.favorite_next` | global | palette only |
| Favorite cycle reverse | `model.favorite_prev` | global | palette only |
| Switch to tab 1 | `tab.slot_1` | global | `<leader>1`, `ctrl+1` |
| Switch to tab 2 | `tab.slot_2` | global | `<leader>2`, `ctrl+2` |
| Switch to tab 3 | `tab.slot_3` | global | `<leader>3`, `ctrl+3` |
| Switch to tab 4 | `tab.slot_4` | global | `<leader>4`, `ctrl+4` |
| Switch to tab 5 | `tab.slot_5` | global | `<leader>5`, `ctrl+5` |
| Switch to tab 6 | `tab.slot_6` | global | `<leader>6`, `ctrl+6` |
| Switch to tab 7 | `tab.slot_7` | global | `<leader>7`, `ctrl+7` |
| Switch to tab 8 | `tab.slot_8` | global | `<leader>8`, `ctrl+8` |
| Switch to tab 9 | `tab.slot_9` | global | `<leader>9`, `ctrl+9` |
| Switch to tab 10 | `tab.slot_10` | global | `<leader>0`, `ctrl+0` |
| Next tab | `tab.next` | global | `ctrl+tab`, `alt+down` |
| Previous tab | `tab.prev` | global | `ctrl+shift+tab`, `alt+up` |
| Close tab | `tab.close` | global | `alt+w`, `<leader>w` |
| Reopen closed tab | `tab.reopen` | global | `ctrl+shift+t` |
| Stash prompt | `stash.push` | global | palette only |
| Stash pop | `stash.pop` | global | palette only |
| Stash list | `stash.list` | global | palette only |
| Toggle terminal title | `app.terminal_title.toggle` | global | palette only |
| Suspend terminal | `app.suspend` | global | `ctrl+z` |
| Open docs | `app.docs` | global | palette only |
| Copy session ID | `session.copy_id` | session | palette only |
| Copy session transcript | `session.copy_transcript` | session | palette only |
| Switch to light or dark mode | `theme.toggle_mode` | global | palette only |
| Toggle permission prompt fullscreen | `permission.fullscreen` | session | `ctrl+f` |
| Toggle subagent picker | `session.subagents` | session | `down` |
| Error details | `error.details` | session | palette only |
| Redo prompt edit | `composer.redo` | global | `ctrl+.`, `super+shift+z` |
| Composer: select all | `composer.select_all` | global | `super+a` |
| Composer: select left | `composer.select_left` | global | `shift+left` |
| Composer: select right | `composer.select_right` | global | `shift+right` |
| Composer: select word left | `composer.select_word_left` | global | `alt+shift+b`, `alt+shift+left` |
| Composer: select word right | `composer.select_word_right` | global | `alt+shift+f`, `alt+shift+right` |
| Composer: select to line start | `composer.select_line_start` | global | `ctrl+shift+a` |
| Composer: select to line end | `composer.select_line_end` | global | `ctrl+shift+e` |
| Composer: go to buffer start | `composer.buffer_start` | global | palette only |
| Composer: go to buffer end | `composer.buffer_end` | global | palette only |
| Composer: delete word forward | `composer.delete_word_forward` | global | `alt+d`, `alt+delete`, `ctrl+delete` |
| Composer: kill to line start | `composer.kill_to_line_start` | global | `ctrl+u` |
| Connect an integration | `app.provider_connect` | global | palette only |
| MCP servers | `app.mcp_list` | global | palette only |
| Connect to Bellu Intel | `intel.connect` | global | palette only |
| Host your own graph | `intel.own_graph` | global | palette only |
| Clear session | `session.clear` | session | palette only |
| Clear completed todos | `todos.clear_completed` | session | palette only |
| Show completed todos | `todos.show_completed` | session | palette only |
| View debug info | `app.debug_info` | global | palette only |
| Clear prompt | `composer.clear` | home, session | `ctrl+c` |
| Composer: queue prompt | `composer.queue` | global | `<leader>return` |
| Composer: paste from clipboard | `composer.paste` | global | `ctrl+v` |
| Open session or project | `dialog.open_recent` | global | `ctrl+o` |
| Variant cycle | `variant.cycle` | global | `ctrl+t` |
| Switch model variant | `variant.list` | global | palette only |
| Skills | `skill.picker` | global | palette only |
| Fork session | `session.fork_dialog` | session | palette only |
| Manage workspaces | `workspace.list` | global | palette only |
| Create worktree | `workspace.create` | global | palette only |
| Open diff viewer | `diff.open` | global | palette only |
| Diff viewer: next hunk | `diff.hunk.next` | diff | `]` |
| Diff viewer: previous hunk | `diff.hunk.prev` | diff | `[` |
| Diff viewer: next file | `diff.file.next` | diff | `n`, `alt+down` |
| Diff viewer: previous file | `diff.file.prev` | diff | `p`, `alt+up` |
| Diff viewer: scroll down one line | `diff.scroll.down` | diff | `j`, `down` |
| Diff viewer: scroll up one line | `diff.scroll.up` | diff | `k`, `up` |
| Diff viewer: scroll down one page | `diff.scroll.page_down` | diff | `pgdn`, `ctrl+f` |
| Diff viewer: scroll up one page | `diff.scroll.page_up` | diff | `pgup`, `ctrl+b` |
| Diff viewer: scroll down half a page | `diff.scroll.half_down` | diff | `ctrl+d` |
| Diff viewer: scroll up half a page | `diff.scroll.half_up` | diff | `ctrl+u` |
| Diff viewer: go to the start | `diff.scroll.first` | diff | `g g`, `home` |
| Diff viewer: go to the end | `diff.scroll.last` | diff | `G`, `end` |
| Diff viewer: switch unified and split | `diff.view.toggle` | diff | `v` |
| Diff viewer: show or hide the file tree | `diff.tree.toggle` | diff | `b` |
| Diff viewer: selected file or all files | `diff.single.toggle` | diff | `s` |
| Diff viewer: switch source | `diff.source.switch` | diff | `d` |
| Diff viewer: full screen | `diff.fullscreen` | diff | `f` |
| Diff viewer: mark the file as reviewed | `diff.review.mark` | diff | `m` |
| Diff viewer: file menu | `diff.file.menu` | diff | palette only |
| Diff viewer: reload the files | `diff.reload` | diff | palette only |
| Diff viewer: show the keys | `diff.help` | diff | `?` |
| Diff viewer: close | `diff.close` | diff | `esc`, `q` |
| View media | `session.view_media` | session | `<leader>i` |
| Show jobs | `session.jobs.show` | session | palette only |
| Focus session pane | `pane.focus_left` | global | `<leader>left` |
| Focus right pane | `pane.focus_right` | global | `<leader>right` |
| Copy last assistant message | `session.copy_last_assistant` | session | `<leader>y` |
| Rename session | `session.rename` | session | `ctrl+r` |
| Undo prompt edit | `composer.undo` | home, session | `ctrl+-`, `super+z` |
| Composer: move left | `composer.move_left` | home, session | `ctrl+b` |
| Composer: move right | `composer.move_right` | home | `ctrl+f` |
| Composer: go to line start | `composer.line_home` | home, session | `ctrl+a` |
| Composer: go to line end | `composer.line_end` | home, session | `ctrl+e` |
| Composer: go to visual line start | `composer.visual_line_home` | home, session | `alt+a` |
| Composer: go to visual line end | `composer.visual_line_end` | home, session | `alt+e` |
| Composer: select to visual line start | `composer.select_visual_line_home` | home, session | `alt+shift+a` |
| Composer: select to visual line end | `composer.select_visual_line_end` | home, session | `alt+shift+e` |
| Composer: select to buffer start | `composer.select_buffer_start` | home, session | `shift+home` |
| Composer: select to buffer end | `composer.select_buffer_end` | home, session | `shift+end` |
| Composer: select up | `composer.select_up` | home, session | `shift+up` |
| Composer: select down | `composer.select_down` | home, session | `shift+down` |
| Composer: delete line | `composer.delete_line` | home, session | `ctrl+shift+d` |
| Composer: delete to line end | `composer.delete_to_line_end` | home, session | `ctrl+k` |
| Composer: delete character | `composer.delete_char` | home, session | `ctrl+d`, `delete`, `shift+delete` |
| Composer: delete word backward | `composer.delete_word_backward` | home, session | `ctrl+w`, `ctrl+backspace`, `alt+backspace` |
| Composer: move word forward | `composer.word_forward` | home, session | `alt+f`, `alt+right`, `ctrl+right` |
| Composer: move word backward | `composer.word_backward` | home, session | `alt+b`, `alt+left`, `ctrl+left` |
| Composer: complete the suggestion | `composer.autocomplete_complete` | home, session | `tab` |
| Composer: previous suggestion | `composer.autocomplete_prev` | home, session | `ctrl+p` |
| Composer: next suggestion | `composer.autocomplete_next` | home, session | `ctrl+n` |
| Lock or unlock theme mode | `theme.lock` | global | palette only |
| Terminal theme | `theme.terminal` | global | palette only |
| Update | `app.update` | global | palette only |
| Reload configuration | `config.reload` | global | palette only |
| Show diagnostics | `app.diagnostics` | global | palette only |
| Toggle animations | `toggle.animations` | global | palette only |
| Toggle file context | `toggle.file_context` | global | palette only |
| Toggle diff wrapping | `toggle.diff_wrap` | global | palette only |
| Toggle paste summary | `toggle.paste_summary` | global | palette only |
| Next unread tab | `tab.unread_next` | global | `alt+shift+down` |
| Previous unread tab | `tab.unread_prev` | global | `alt+shift+up` |
| Tab history back | `tab.history_back` | global | palette only |
| Tab history forward | `tab.history_forward` | global | `ctrl+i` |
| Session statistics | `route.stats` | global | palette only |
| Component gallery | `route.gallery` | global | palette only |
| Show or hide terminal pane | `panel.terminal_toggle` | session | `<leader>t` |
| Close terminal pane | `panel.terminal_hide` | session | `<leader>up` |
| Terminal panel: full screen | `panel.terminal_fullscreen` | dialog | palette only |
| Select terminal | `panel.terminal_select` | session | `<leader>down` |
| New terminal | `panel.terminal_new` | dialog | palette only |
| Terminal panel: focus the tab row | `panel.terminal_tabs` | dialog | palette only |
| Jump to last user message | `timeline.jump_last_user` | session | `alt+end` |
| Go to error | `timeline.goto_error` | session | palette only |
| Go to request | `timeline.goto_request` | session | palette only |
| Run the toast action | `toast.action` | global | palette only |
| Toggle markdown source | `timeline.markdown_source.toggle` | session | palette only |
| Go to parent session | `session.back_to_parent` | session | `up` |
| View shell output | `timeline.shell_output` | session | palette only |
| Show script details | `timeline.script_details` | session | palette only |
| Cycle turn summary | `timeline.turn_summary.cycle` | session | palette only |
| Show tokens per second | `timeline.tps.toggle` | session | palette only |
| Verbosity: Low | `view.verbosity.cycle` | session | palette only |
| Toggle session scrollbar | `view.scrollbar.toggle` | session | palette only |
| Scroll on send | `view.submit_scroll.toggle` | session | palette only |
| Toggle compaction summary | `timeline.compaction.toggle` | session | palette only |
| Group related tool calls | `timeline.activity.toggle` | session | palette only |
| Toggle which-key | `which-key.toggle` | global | `ctrl+alt+k` |
| Toggle which-key layout | `which-key.layout.toggle` | global | `ctrl+alt+shift+k` |
| Toggle which-key pending preview | `which-key.pending.toggle` | global | `ctrl+alt+shift+p` |
| Show migration note | `help.migration_note` | global | palette only |
| Change working directory | `workspace.workdir` | session | palette only |
| Move draft to new worktree | `workspace.move_draft` | session | palette only |

## Migration: changed defaults

Saved user keybindings stay valid and keep replacing the defaults of their action.
Only actions that rely on the default chord change.

| Action | Old chords | New chords | Note |
|---|---|---|---|
| Command palette | `ctrl+p` | `ctrl+p`, `ctrl+shift+p`, `super+k` |  |
| Insert newline | `shift+return`, `ctrl+j` | `shift+return`, `ctrl+return`, `alt+return`, `ctrl+j` |  |
| Agent cycle | `tab` | `shift+tab` | tab is now Composer: complete the suggestion |
| Agent cycle reverse | `shift+tab` | palette only | shift+tab is now Agent cycle |
| Page up | `pgup` | `pgup`, `ctrl+alt+b` |  |
| Page down | `pgdn` | `pgdn`, `ctrl+alt+f` |  |
| Half page up | `ctrl+u` | `ctrl+alt+u` | ctrl+u is now Composer: kill to line start; ctrl+u is now Diff viewer: scroll up half a page |
| Half page down | `ctrl+d` | `ctrl+alt+d` | ctrl+d is now Exit the app; ctrl+d is now Diff viewer: scroll down half a page; ctrl+d is now Composer: delete character |
| First message | `home` | `ctrl+g`, `home`, `alt+home` |  |
| Last message | `end` | `ctrl+alt+g`, `end` |  |
| New session | `<leader>n` | `<leader>n`, `alt+1` |  |
| Model cycle | `<leader>M` | `f2` |  |
| Model cycle reverse | `<leader>N` | `shift+f2` |  |
| Switch theme | `<leader>t` | palette only | <leader>t is now Show or hide terminal pane |
| Help | `<leader>h` | palette only |  |
| Show or hide sidebar | `<leader>b` | `ctrl+s`, `<leader>b` |  |
| Go home | `<leader>g` | palette only | <leader>g is now Jump to message |
| Search | `<leader>/` | palette only |  |
| Toggle thinking blocks visibility | `<leader>k` | palette only |  |
| Toggle tool detail | `<leader>o` | palette only |  |
| Toggle timestamps | `<leader>i` | palette only | <leader>i is now View media |
| Exit the app | `<leader>q` | `ctrl+c`, `ctrl+d`, `<leader>q` |  |
| Copy selection | `ctrl+shift+c`, `<leader>y` | `ctrl+shift+c` | <leader>y is now Copy last assistant message |
| Go to Projects | `<leader>P` | palette only |  |
| Go to Customize | `<leader>C` | `alt+5` |  |
| Open settings | `<leader>S` | palette only |  |
| Go to Security Findings | `<leader>F` | `alt+2` |  |
| Go to Security BOM | `<leader>B` | `alt+4` |  |
| Go to Security Scanners | `<leader>D` | `alt+3` |  |
| Panel: changed files and diffs | `<leader>d` | palette only |  |
| Panel: files | `<leader>f` | palette only | <leader>f is now Find in session |
| Panel: context and token statistics | `<leader>p` | palette only |  |
| Panel: background tasks | `<leader>j` | palette only |  |
| View queued prompts | `<leader>Q` | palette only |  |
| Panel: worktrees | `<leader>w` | palette only | <leader>w is now Close tab |
| Panel: schedules | `<leader>z` | palette only |  |
| Panel: artifacts | `<leader>v` | palette only |  |
| Panel: terminal | `<leader>T` | palette only |  |
| Find in session | `<leader>?` | `<leader>f`, `super+f` |  |
| Jump to message | `<leader>J` | `<leader>g` |  |
| Next user message | `<leader>]` | `super+alt+]` |  |
| Previous user message | `<leader>[` | `super+alt+[` |  |
| Favorite cycle | `<leader>.` | palette only |  |
| Favorite cycle reverse | `<leader>,` | palette only |  |
| Switch to tab 1 | `<leader>1` | `<leader>1`, `ctrl+1` |  |
| Switch to tab 2 | `<leader>2` | `<leader>2`, `ctrl+2` |  |
| Switch to tab 3 | `<leader>3` | `<leader>3`, `ctrl+3` |  |
| Switch to tab 4 | `<leader>4` | `<leader>4`, `ctrl+4` |  |
| Switch to tab 5 | `<leader>5` | `<leader>5`, `ctrl+5` |  |
| Switch to tab 6 | `<leader>6` | `<leader>6`, `ctrl+6` |  |
| Switch to tab 7 | `<leader>7` | `<leader>7`, `ctrl+7` |  |
| Switch to tab 8 | `<leader>8` | `<leader>8`, `ctrl+8` |  |
| Switch to tab 9 | `<leader>9` | `<leader>9`, `ctrl+9` |  |
| Next tab | `<leader>right` | `ctrl+tab`, `alt+down` | <leader>right is now Focus right pane |
| Previous tab | `<leader>left` | `ctrl+shift+tab`, `alt+up` | <leader>left is now Focus session pane |
| Close tab | `<leader>W` | `alt+w`, `<leader>w` |  |
| Reopen closed tab | `<leader>R` | `ctrl+shift+t` |  |
| Stash prompt | `<leader>Z` | palette only |  |
| Stash list | `<leader>L` | palette only |  |
| Toggle terminal title | `<leader>E` | palette only |  |
| Suspend terminal | `<leader>ctrl+z` | `ctrl+z` |  |
| Open docs | `<leader>H` | palette only |  |
| Copy session ID | `<leader>I` | palette only |  |
| Copy session transcript | `<leader>Y` | palette only |  |
| Switch to light or dark mode | `<leader>A` | palette only |  |
| Toggle subagent picker | `<leader>down` | `down` | <leader>down is now Select terminal |
| Error details | `<leader>!` | palette only |  |
| Redo prompt edit | `ctrl+y`, `ctrl+shift+z` | `ctrl+.`, `super+shift+z` |  |
| Composer: select all | `ctrl+a` | `super+a` | ctrl+a is now Composer: go to line start |
| Composer: select word left | `ctrl+shift+left` | `alt+shift+b`, `alt+shift+left` |  |
| Composer: select word right | `ctrl+shift+right` | `alt+shift+f`, `alt+shift+right` |  |
| Composer: select to line start | `shift+home` | `ctrl+shift+a` | shift+home is now Composer: select to buffer start |
| Composer: select to line end | `shift+end` | `ctrl+shift+e` | shift+end is now Composer: select to buffer end |
| Composer: go to buffer start | `ctrl+home` | palette only |  |
| Composer: go to buffer end | `ctrl+end` | palette only |  |
| Composer: delete word forward | `alt+d`, `ctrl+delete` | `alt+d`, `alt+delete`, `ctrl+delete` |  |
| Composer: kill to line start | `alt+u` | `ctrl+u` |  |
| Connect an integration | `<leader>@` | palette only |  |
| MCP servers | `<leader>#` | palette only |  |
| Clear session | `<leader>ctrl+n` | palette only |  |
| Clear completed todos | `<leader>ctrl+t` | palette only |  |
| Show completed todos | `<leader>ctrl+g` | palette only |  |
| View debug info | `<leader>ctrl+d` | palette only |  |
| Clear prompt | `ctrl+l` | `ctrl+c` |  |
| Composer: paste from clipboard | `ctrl+v`, `alt+v` | `ctrl+v` |  |
| Open session or project | `<leader>O` | `ctrl+o` |  |
| Switch model variant | `<leader>%` | palette only |  |
| Skills | `<leader>K` | palette only |  |
| Fork session | `<leader>U` | palette only |  |
| Manage workspaces | `<leader>X` | palette only |  |
| Create worktree | `<leader>=` | palette only |  |
| Open diff viewer | `<leader>V` | palette only |  |
| Diff viewer: scroll down one page | `pgdn`, `space` | `pgdn`, `ctrl+f` |  |
| Diff viewer: scroll up one page | `pgup`, `b` | `pgup`, `ctrl+b` | b is now Diff viewer: show or hide the file tree |
| Diff viewer: show or hide the file tree | `t` | `b` |  |
| Diff viewer: switch source | `o` | `d` |  |
| Diff viewer: file menu | `.` | palette only |  |
| Diff viewer: reload the files | `r` | palette only |  |
| View media | `<leader>ctrl+e` | `<leader>i` |  |
| Show jobs | `<leader>ctrl+b` | palette only |  |
| Focus session pane | `<leader>'` | `<leader>left` |  |
| Focus right pane | `<leader>"` | `<leader>right` |  |
| Lock or unlock theme mode | `alt+l` | palette only |  |
| Terminal theme | `<leader>`` | palette only |  |
| Update | `<leader>0` | palette only | <leader>0 is now Switch to tab 10 |
| Reload configuration | `<leader>>` | palette only |  |
| Show diagnostics | `<leader>G` | palette only |  |
| Toggle animations | `alt+,` | palette only |  |
| Toggle file context | `alt+.` | palette only |  |
| Toggle diff wrapping | `alt+/` | palette only |  |
| Toggle paste summary | `alt+\` | palette only |  |
| Next unread tab | `<leader>}` | `alt+shift+down` |  |
| Previous unread tab | `<leader>{` | `alt+shift+up` |  |
| Tab history back | `<leader>(` | palette only |  |
| Tab history forward | `<leader>)` | `ctrl+i` |  |
| Session statistics | `<leader>$` | palette only |  |
| Component gallery | `<leader>&` | palette only |  |
| Show or hide terminal pane | `<leader>~` | `<leader>t` |  |
| Close terminal pane | `alt+`` | `<leader>up` |  |
| Terminal panel: full screen | `alt+=` | palette only |  |
| Select terminal | `alt+;` | `<leader>down` |  |
| New terminal | `alt+'` | palette only |  |
| Terminal panel: focus the tab row | `alt+-` | palette only |  |
| Jump to last user message | `<leader>^` | `alt+end` |  |
| Go to error | `<leader>-` | palette only |  |
| Go to request | `<leader>_` | palette only |  |
| Run the toast action | `<leader>tab` | palette only |  |
| Toggle markdown source | `<leader>;` | palette only |  |
| Go to parent session | `<leader><` | `up` |  |
| View shell output | `<leader>+` | palette only |  |
| Show script details | `<leader>ctrl+k` | palette only |  |
| Cycle turn summary | `<leader>ctrl+y` | palette only |  |
| Show tokens per second | `<leader>ctrl+o` | palette only |  |
| Verbosity: Low | `alt+e` | palette only | alt+e is now Composer: go to visual line end |
| Toggle session scrollbar | `alt+s` | palette only |  |
| Scroll on send | `alt+w` | palette only | alt+w is now Close tab |
| Toggle compaction summary | `alt+c` | palette only |  |
| Group related tool calls | `alt+x` | palette only |  |
| Change working directory | `<leader>ctrl+w` | palette only |  |
| Move draft to new worktree | `<leader>alt+n` | palette only |  |
