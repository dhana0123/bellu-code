# Implementation Plan: TUI Reference Consistency

## Overview

Each task covers one page or area. Read the reference TUI source for that page only, at the moment you start the task. Never read the whole reference up front. There is no design.md; `requirements.md` and `changes-table.md` in this folder are the context. Implementation language: Go (Bubble Tea v2).

`$REF` is the read-only reference checkout (the folder the user named for this spec; its path is not written here because of the Standing Rule). All reference paths below are relative to `$REF/packages/tui/src/`. Do not edit anything under `$REF`.

## Standing Rule for Every Task

The name of the reference TUI must not appear in any file written for this feature, in any casing, spacing, hyphen or underscore variant. Call it "the reference TUI". This covers code, identifiers, comments, strings, file names, fixtures, golden frames, test names, docs and the Keymap_Reference. Bellu keeps only its own name, its logo art and the Bellu_Theme colors (primary `#FF4A23`). No new Core endpoints.

Every task below also requires:
- `go run ./tools/tuicheck forbidden --mode=fast` exits 0 for the touched files.
- If a default chord changed, `go run ./tools/tuicheck keymap` exits 0.
- Requirements: 13.5, 13.6, 14.3 (see "Standing Rule for Every Task" in requirements.md).

"Done when" for every page task means: `go build ./...`, `go vet ./internal/tui/...`, `go test ./internal/tui/...` for the touched packages pass, and the affected golden frames are regenerated and checked by eye at 60x16, 80x24 and 140x40.

## Tasks

- [ ] 1. Keymap foundation: Chord_List defaults, user override, migration note
  - [ ] 1.1 Implement keymap foundation: Chord_List defaults, user override, migration note
    - Replace the default chords with the reference Chord_List table, several chords per action, and remove default chords from Bellu-only actions. A user override replaces the whole list for that action. Saved user keybindings stay valid.
    - Requirements: 1.1–1.16, 2.1–2.7, 3.1–3.9
    - Reference (read only, this page only): `config/keybind.ts`, `context/keymap.tsx` (grep `leader`, `default` if the files are large)
    - Bellu files: `internal/tui/keys/defaults.go`, `keys/resolve.go`, `keys/seq.go`, `keys/keyseq.go`, `keys/reference_actions.go`, `keys/ext_*.go`, `keys/ext22_*.go`
    - Done when: build, vet, `go test ./internal/tui/keys/...` pass; `go run ./tools/tuicheck keymap` exits 0 against the table you wrote in this task.
  - [ ]* 1.2 Write a property test: an override list replaces the default list and never merges with it
    - _Requirements: 2.3_

- [ ] 2. Leader pending state, which-key panel, help dialog
  - [ ] 2.1 Implement leader pending state, which-key panel, help dialog
    - Implement the leader pending indicator, timeout, Which_Key_Panel (Deviation D9) and the Help dialog including the Migration_Note (D16).
    - Requirements: 6.1–6.11
    - Reference (read only, this page only): `ui/dialog-help.tsx`, `context/keymap.tsx` (grep `leader`, `pending`)
    - Bellu files: `internal/tui/keys/leader.go`, `keys/seqmatch.go`, `internal/tui/views/dialogs/` (help dialog), `internal/tui/app/model.go`
    - Done when: build, vet, `go test ./internal/tui/keys/... ./internal/tui/views/... ./internal/tui/app/...` pass; help and which-key golden frames regenerated and checked at 60x16, 80x24 and 140x40.
  - [ ]* 2.2 Write a test for leader timeout and cancel with `esc`
    - _Requirements: 6.5, 6.8_

- [ ] 3. Command palette and slash aliases
  - [ ] 3.1 Implement command palette and slash aliases
    - Match palette groups, titles, order, chord column and layout. Add Slash_Aliases; Core_Commands win on a name clash (D13). Keep the "Bellu" group (D7) and omitted features (D12).
    - Requirements: 4.1–4.17, 5.1–5.5
    - Reference (read only, this page only): `component/command-palette.tsx`, `ui/dialog-select.tsx`, `feature-plugins/prompt/footer.tsx` (grep `slash`)
    - Bellu files: `internal/tui/keys/palette.go`, `keys/ext22_cmds.go`, `internal/tui/term/palette_query.go`, `internal/tui/views/dialogs/` (palette), `internal/tui/composer/` (slash menu)
    - Done when: build, vet, `go test ./internal/tui/keys/... ./internal/tui/composer/... ./internal/tui/views/...` pass; palette golden frames regenerated and checked at 60x16, 80x24 and 140x40.
  - [ ]* 3.2 Write a test that a Slash_Alias never shadows a Core_Command
    - _Requirements: 5.3_

- [ ] 4. Home screen
  - [ ] 4.1 Implement home screen
    - Match layout, wording, logo position (Bellu logo art kept), prompt box, tips and footer.
    - Requirements: 7.1–7.11
    - Reference (read only, this page only): `routes/home.tsx`, `feature-plugins/home/footer.tsx`, `component/logo.tsx` (layout only)
    - Bellu files: `internal/tui/views/home/`, `internal/tui/views/screens/`, `internal/tui/app/layout.go`, `app/layout_full.go`
    - Done when: build, vet, `go test ./internal/tui/views/... ./internal/tui/app/...` pass; home golden frames regenerated and checked at 60x16, 80x24 and 140x40.

- [ ] 5. Session screen and prompt footer
  - [ ] 5.1 Implement session screen and prompt footer
    - Match header, message column width and padding, prompt box, status line and footer hints.
    - Requirements: 8.1–8.18
    - Reference (read only, this page only): `routes/session/index.tsx`, `routes/session/composer/index.tsx`, `feature-plugins/prompt/footer.tsx`
    - Bellu files: `internal/tui/views/session/`, `internal/tui/views/composerui/`, `internal/tui/composer/`, `internal/tui/app/layout_slots.go`
    - Done when: build, vet, `go test ./internal/tui/views/... ./internal/tui/composer/... ./internal/tui/app/...` pass; session golden frames regenerated and checked at 60x16, 80x24 and 140x40.

- [ ] 6. Sidebar
  - [ ] 6.1 Implement sidebar
    - Match section order, titles, wide-screen threshold and toggle. The "Limit" section shows only when the Core reports a limit (D10).
    - Requirements: 9.1–9.10
    - Reference (read only, this page only): `routes/session/sidebar.tsx`, `feature-plugins/sidebar/context.tsx`, `feature-plugins/sidebar/mcp.tsx`, `feature-plugins/sidebar/todo.tsx`, `feature-plugins/sidebar/footer.tsx` (read only the ones you need)
    - Bellu files: `internal/tui/views/panels/`, `internal/tui/app/sidebar_mcp.go`, `internal/tui/app/layout.go`
    - Done when: build, vet, `go test ./internal/tui/views/... ./internal/tui/app/...` pass; sidebar golden frames regenerated and checked at 60x16, 80x24 and 140x40.

- [ ] 7. Settings dialog and default values
  - [ ] 7.1 Implement settings dialog and default values
    - Match Settings_Dialog rows, titles and defaults. Keep the Settings page route (D8), animations default (D4) and tab layout value mapping (D15).
    - Requirements: 10.1–10.8
    - Reference (read only, this page only): `component/dialog-config.tsx`, `config/index.tsx` (grep `default`)
    - Bellu files: `internal/tui/prefs/prefs.go`, `internal/tui/views/dialogs/` (settings), `internal/tui/views/pages/`, `internal/tui/statefiles/`
    - Done when: build, vet, `go test ./internal/tui/prefs/... ./internal/tui/views/... ./internal/tui/statefiles/...` pass; settings golden frames regenerated and checked at 60x16, 80x24 and 140x40.
  - [ ]* 7.2 Write a round-trip test for saved prefs with the old `bottom` and `side` tab layout values
    - _Requirements: 8.4_

- [ ] 8. Dialogs: session list, model, MCP, workspaces, queued prompts, titles and footers
  - [ ] 8.1 Implement dialogs: session list, model, MCP, workspaces, queued prompts, titles and footers
    - Match titles, footer hints, empty states and row layout for each dialog.
    - Requirements: 11.1–11.13
    - Reference (read only, one dialog at a time): `component/dialog-session-list.tsx`, `component/dialog-model.tsx`, `component/dialog-mcp.tsx`, `component/dialog-workspaces.tsx`, `ui/dialog-select.tsx`; queued prompts: grep `queue` under `routes/session/composer/`
    - Bellu files: `internal/tui/views/dialogs/`, `internal/tui/app/extended_dialogs.go`, `app/dialog_factories.go`, `app/queue_effects.go`, `app/provider_effects.go`
    - Done when: build, vet, `go test ./internal/tui/views/... ./internal/tui/app/...` pass; dialog golden frames regenerated and checked at 60x16, 80x24 and 140x40.

- [ ] 9. Toasts
  - [ ] 9.1 Implement toasts
    - Match wording, placement, variants and expiry. Keep "Signed in to Bellu" (D6).
    - Requirements: 12.1–12.10
    - Reference (read only, this page only): `ui/toast.tsx`, then grep `toast.show` in the file for the message you are changing
    - Bellu files: `internal/tui/app/mouse_toast.go`, `internal/tui/golden/golden_toast_test.go`, `internal/tui/views/` (toast view), `internal/tui/store/`
    - Done when: build, vet, `go test ./internal/tui/app/... ./internal/tui/golden/... ./internal/tui/views/...` pass; toast golden frames regenerated and checked at 60x16, 80x24 and 140x40.
  - [ ]* 9.2 Write a test for toast expiry timing
    - _Requirements: 12.3_

- [ ] 10. Mouse behavior per page
  - [ ] 10.1 Implement mouse behavior per page
    - Match the reference TUI per page: click targets, drag select with copy, wheel scroll, tab clicks, sidebar section collapse, pane resize handle, dialog row click. Bubble Tea v2 reports the same terminal mouse events. Do this one page at a time and read only the reference file for that page.
    - Requirements: 16.1–16.8
    - Reference (read only, this page only): `ui/pane-resize-handle.tsx`, `ui/pane-resize.ts`, `util/selection.ts`, `component/session-tabs.tsx`, `routes/session/sidebar.tsx` (grep `onMouse`), `ui/dialog-select.tsx` (grep `onMouse`)
    - Bellu files: `internal/tui/app/mouse_focus.go`, `mouse_links.go`, `mouse_resize.go`, `mouse_select.go`, `mouse_toast.go`, `handlers_tabs.go`, `internal/tui/keys/wheel.go`, `internal/tui/term/guard.go`
    - Done when: build, vet, `go test ./internal/tui/app/... ./internal/tui/keys/... ./internal/tui/term/...` pass; affected golden frames regenerated and checked at 60x16, 80x24 and 140x40.
  - [ ]* 10.2 Write a test for wheel scroll step and drag-select range
    - _Requirements: 16.2, 16.3_

- [ ] 11. Keymap check tool, Keymap_Reference, parity matrix and REPORT.md
  - [ ] 11.1 Implement keymap check tool, Keymap_Reference, parity matrix and REPORT.md
    - Add the `keymap` and `parity --report` modes to `tools/tuicheck`. Write `keymap_ref.json` (every action: id, context, title, reference list, Bellu list, Deviation id). Map Changes_Table sections A to I to requirements in `matrix.json`, then regenerate `REPORT.md`. Add the Forbidden_Check scan of `keymap_ref.json` and the CI step.
    - Requirements: 14.1–14.8, 13.1–13.8
    - Reference (read only, this page only): none beyond what tasks 1 to 10 read; use `changes-table.md` in this folder.
    - Bellu files: `tools/tuicheck/main.go`, `tools/tuicheck/workflow_test.go`, `internal/tui/parity/keymap_ref.json`, `internal/tui/parity/matrix.json`, `internal/tui/parity/REPORT.md`, `.github/workflows/` (TUI check step)
    - Done when: build, vet, `go test ./tools/tuicheck/... ./internal/tui/parity/...` pass; `go run ./tools/tuicheck keymap`, `parity --report` and `forbidden` exit 0.
  - [ ]* 11.2 Write a test that every action in the Keymap_Reference has a Deviation id when its two lists differ
    - _Requirements: 14.1_

- [ ] 12. Final check: all tests, forbidden check, PTY test
  - [ ] 12.1 Implement final check: all tests, forbidden check, PTY test
    - Run the full TUI test suite and the Forbidden_Check in full mode. Add a PTY test for leader, which-key and mouse input.
    - Requirements: 15.1–15.8
    - Reference (read only, this page only): none.
    - Bellu files: `internal/tui/termtest/`, `internal/tui/golden/`, `tools/tuicheck/`
    - Done when: `go build ./...`, `go vet ./...`, `go test ./internal/tui/... ./tools/tuicheck/...`, `go run ./tools/tuicheck forbidden` (full), `keymap` and `parity` all pass; all golden frames checked at 60x16, 80x24 and 140x40.

## Notes

- Tasks marked `*` are optional and can be skipped for a faster first pass.
- Read the reference per page, just in time. If a hinted path does not exist, grep the hint under `$REF/packages/tui/src/`.
- Each task references criteria ranges of requirements.md; open the requirement for the exact criteria.

## Task Dependency Graph

```json
{
  "waves": [
    { "id": 0, "tasks": ["1.1"] },
    { "id": 1, "tasks": ["1.2"] },
    { "id": 2, "tasks": ["2.1"] },
    { "id": 3, "tasks": ["2.2"] },
    { "id": 4, "tasks": ["3.1"] },
    { "id": 5, "tasks": ["3.2"] },
    { "id": 6, "tasks": ["4.1"] },
    { "id": 7, "tasks": ["5.1"] },
    { "id": 8, "tasks": ["6.1"] },
    { "id": 9, "tasks": ["7.1"] },
    { "id": 10, "tasks": ["7.2"] },
    { "id": 11, "tasks": ["8.1"] },
    { "id": 12, "tasks": ["9.1"] },
    { "id": 13, "tasks": ["9.2"] },
    { "id": 14, "tasks": ["10.1"] },
    { "id": 15, "tasks": ["10.2"] },
    { "id": 16, "tasks": ["11.1"] },
    { "id": 17, "tasks": ["11.2"] },
    { "id": 18, "tasks": ["12.1"] }
  ]
}
```
