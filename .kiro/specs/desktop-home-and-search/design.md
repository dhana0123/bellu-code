# Design Document

## Overview

Two shell changes in `web/packages/app`:

1. Every Home control navigates to `/projects`. This is a one-line change in each of the three handlers that map Home to `/` today, plus a label change.
2. A `SearchModal` replaces `focusHomeSearch` as the target of the Search action. It is a Kobalte dialog with a combobox field, three tabs and one listbox. Results are built by pure functions in `shell/search/logic.ts`, so ranking, grouping and keyboard movement are tested without a DOM.

No server change. Projects and sessions come from `useShellData()`. Files come from `client.fs.find`, which searches one session's folder, so files are searched only on a session route; the Files tab and group do not exist elsewhere. Opening a file calls `dock.openFile`, which opens the right dock and shows the file in it. Opening a project writes the Home selection and shows the Home composer, like the sidebar's New session in project.

## Current code

| Place | Today | Change |
| --- | --- | --- |
| `shell/shell.tsx` `webAction` | `"home"` → `navigate("/")`, `"search"` → `focusHomeSearch` | `"home"` → `/projects`; `"search"` → `search.open()` |
| `shell/shell.tsx` keydown | `matchShortcut` `"home"` → `/`, `"search"` → `focusHomeSearch` | same as above |
| `shell/logic/shortcuts.ts` | Mod+B home, Mod+Shift+B sidebar, Mod+Shift+F search | add Mod+K → `"search"` |
| `shell/app-menu.tsx` `WindowBar` | Home button labelled "Home" | label "Projects", pressed on `/projects` |
| `shell/nav-sidebar.tsx` | Search icon → `focusHomeSearch` | Search icon → `search.open()` |
| `desktop/src/main/menu.ts` | View → "Home" | label "Projects" (action id stays `"home"`) |
| `home/home.tsx` | listens for `FOCUS_SEARCH_EVENT` | unchanged; `focusHomeSearch` is still used by "New session in project" |

`focusHomeSearch` stays exported: the project rows' "New session" button uses it to focus the Home composer.

## Architecture

```mermaid
flowchart LR
  WB[WindowBar Search] --> O
  SB[Sidebar Search] --> O
  NM[Native menu Search] -->|web action| O
  KB[Mod+K / Mod+Shift+F] --> O
  O[search.open] --> M[SearchModal]
  M --> L[logic.ts: buildResults]
  SD[useShellData.sessions] --> L
  F[createFileSearch: client.fs.find, 150 ms debounce] --> L
  A[searchActions: from webAction] --> L
  M -->|open result| R{kind}
  R -->|session| N1[navigate /session/id]
  R -->|file| N2[dock.openFile]
  R -->|action| N3[action.run]
```

### Files

```
web/packages/app/src/shell/search/
  context.tsx        SearchProvider, useSearch(): { open(), close(), isOpen() }
  logic.ts           pure: matchWords, rankSessions, filterActions, buildResults, moveActive, nextTab
  logic.test.ts      unit tests
  logic.property.test.ts  fast-check properties (see Correctness properties)
  actions.ts         searchActions(deps): ActionItem[]
  file-search.ts     createFileSearch(client, sessionId, query, tab): accessor with debounce and stale-drop
  search-modal.tsx   the dialog
  search-modal.test.tsx
```

`SearchProvider` wraps `ShellBody` inside `Shell`, next to `HeaderSlotProvider`, so the window bar, sidebar and keydown handler all reach it.

## Components and interfaces

### `logic.ts`

```ts
export type Tab = "all" | "sessions" | "files";
export const TABS: readonly Tab[] = ["all", "sessions", "files"];

export interface SessionItem { kind: "session"; id: string; title: string; project: string; updated: number }
export interface FileItem    { kind: "file"; path: string }
export interface ActionItem  { kind: "action"; id: string; label: string; keywords: string[]; shortcut?: string[]; desktopOnly?: boolean; run: () => void }
export type Item = SessionItem | FileItem | ActionItem;

export interface Group { key: "sessions" | "files" | "actions"; label: string; items: Item[]; loading?: boolean; message?: string }

/** Lower-cased words of the query; empty for a blank query. */
export function words(query: string): string[];
/** True when every word occurs in one of the fields, ignoring case. */
export function matchWords(ws: string[], fields: string[]): boolean;
/** Matches, title-prefix first, then newest first, capped at `limit`. */
export function rankSessions(all: readonly SessionItem[], query: string, limit: number): SessionItem[];
export function filterActions(all: readonly ActionItem[], query: string): ActionItem[];
/** Groups in display order for the tab, empty groups removed except a group with a message. */
export function buildResults(input: {
  tab: Tab; query: string; sessions: readonly SessionItem[];
  files: { paths: string[]; loading: boolean; error: boolean } | null; // null: no Current_Session
  actions: readonly ActionItem[];
}): Group[];
/** Flattened items in display order, for the active index. */
export function flatten(groups: Group[]): Item[];
/** Next active index for Up/Down, wrapping; -1 stays -1 when there are no items. */
export function moveActive(index: number, count: number, step: 1 | -1): number;
export function nextTab(tab: Tab, step: 1 | -1): Tab;
export const LIMITS = { all: 8, tab: 50 } as const;
```

Limits: All tab shows 8 sessions and 8 files; the Sessions and Files tabs show 50. Actions are never capped (there are at most 12).

`buildResults` rules, matching Requirement 3 and 5.4:

- `tab = "all"`: Sessions, Files, Actions. The Files group is left out when `files` is `null` or the query is empty.
- `tab = "sessions"`: Sessions only.
- `tab = "files"`: Files only. When `files` is `null` the group has `message: "Open a session to search its files"`. When `files.error` the group has `message: "Could not search files"`.
- A group with no items and no message is removed.

### `actions.ts`

```ts
export function searchActions(deps: {
  run: (action: WebAction) => void;   // the Shell's webAction
  navigate: (path: string) => void;
  native?: (action: NativeAction) => void; // desktop()?.runAction, undefined in a browser
  mac: boolean;
}): ActionItem[];
```

| id | Label | Keywords | Shortcut | Runs |
| --- | --- | --- | --- | --- |
| new-session | New Session | new chat start | — | `run("new-session")` |
| projects | Projects | home repositories | Mod B | `run("home")` |
| back | Go Back | previous history | Alt ← | `run("back")` |
| forward | Go Forward | next history | Alt → | `run("forward")` |
| sidebar | Toggle Sidebar | panel hide show | Mod Shift B | `run("toggle-sidebar")` |
| findings | Findings | security vulnerabilities | — | `navigate("/security/findings")` |
| scanners | Scanners | scan security | — | `navigate("/security/scanners")` |
| bom | BOM | sbom dependencies packages | — | `navigate("/security/bom")` |
| customize | Customize | skills agents rules mcp | — | `navigate("/customize")` |
| settings | Settings | preferences providers | Mod , | `run("settings")` |
| open-folder | Open Folder… | add project directory | Mod O | `run("open-folder")` (desktop only) |
| new-window | New Window | — | Mod Shift N | `native("new-window")` (desktop only) |

Desktop-only items are dropped when `native` is undefined. "Mod" renders as ⌘ on macOS and Ctrl elsewhere.

### `file-search.ts`

```ts
export function createFileSearch(
  client: Client,
  sessionId: Accessor<string | null>,
  query: Accessor<string>,
  limit: Accessor<number>,
): Accessor<{ paths: string[]; loading: boolean; error: boolean } | null>;
```

- Returns `null` while `sessionId()` is null.
- An empty query gives `{ paths: [], loading: false, error: false }` without a request.
- Otherwise it waits 150 ms (the existing `session/logic/debounce`), then calls `client.fs.find(id, { query, limit })`. Each request carries a sequence number; a response whose number is not the latest is dropped (Requirement 5.2). While pending, `paths` keeps the last result and `loading` is true.

### `search-modal.tsx`

Built on `@bellucode/ui` `Dialog` with a custom `DialogContent` class (no padding, `max-w-[560px]`, `mt-[15vh] self-start`). Kobalte provides the focus trap, Escape, outside click and focus return (Requirement 2.5, 2.6).

```
┌────────────────────────────────────────────────────┐
│ 🔍 Search sessions, files, and actions…            │  input, role=combobox
├────────────────────────────────────────────────────┤  hairline
│ [All] Sessions  Files                   Ctrl ← Ctrl →│  role=tablist
│ Sessions                                           │  heading, 12px muted
│ • Agentic mode explanation       hande        3d  │  role=option, bg-selected when active
│ • Bug repro and fix              hande        4d  │
│ Files                                    ◌         │
│ 📄 composer.tsx   web/packages/app/src/session     │
│ Actions                                            │
│ ← Go Back                                  Alt ←   │
│ → Go Forward                               Alt →   │
└────────────────────────────────────────────────────┘
```

State: `query`, `tab`, `active` (index into `flatten(groups())`). An effect resets `active` to 0 when the groups change (Requirement 7.1). Keys on the input:

| Key | Effect |
| --- | --- |
| Down / Up | `moveActive`, then `scrollIntoView({ block: "nearest" })` on the option |
| Enter | open `items[active]` |
| Mod+Left / Mod+Right | `nextTab`; `preventDefault` so the caret does not jump |
| Escape | handled by Kobalte |

Opening a result: close the dialog first, then act, so focus does not return to the old element after navigation. Session → `navigate(sessionPath(id))`. File → `dock.openFile(path)`; `dock.setOpen(true)` if it is closed. Action → `item.run()`.

Each option has `id="search-opt-{n}"`; the input sets `aria-activedescendant` to the active one and `aria-controls` to the listbox (Requirement 7.6).

### Shell wiring

```ts
// shell.tsx
const search = useSearch();
...
else if (action === "home") navigate("/projects");
else if (action === "search") search.open();
...
if (action === "sidebar") toggle();
else if (action === "home") navigate("/projects");
else search.open();
```

`matchShortcut` gains `if (key === "k" && !e.shiftKey) return "search";`. The Shell's keydown listener already runs for all targets, so Mod+K works while a textarea has focus (Requirement 2.7). `search.open()` is idempotent: when the modal is open it re-focuses the input (Requirement 2.3).

`WindowBar` takes a new prop `projectsActive: boolean` (from `location.pathname === "/projects"`) and sets `aria-current="page"` and the `bg-selected` class on the Home button.

## Data models

No new stored data. `SessionItem.project` comes from `useShellData().projectIndex().get(session.project_id)?.name`, falling back to the last segment of `session.directory`.

## Error handling

| Case | Behaviour |
| --- | --- |
| `session.find` rejects | Files group shows "Could not search files"; other groups stay (5.5) |
| Session list not loaded yet | Sessions group is empty; the modal still shows actions |
| Current session deleted while modal open | `sessionId()` becomes null on route change; Files group shows the no-session message |
| Desktop bridge missing | desktop-only actions are not offered |

## Correctness properties

Property-based tests with `fast-check`, in `logic.property.test.ts`.

1. **Every match contains every word.** For random sessions and queries, each item of `rankSessions(all, q, n)` satisfies `matchWords(words(q), [title, project])`. *Validates: 4.2*
2. **No match is dropped below the limit.** `rankSessions(all, q, n).length === min(n, all.filter(match).length)`. *Validates: 4.1, 4.2*
3. **Order.** In `rankSessions`, no title-prefix match follows a non-prefix match, and within each class `updated` does not increase. *Validates: 4.3*
4. **Empty query lists recent.** `rankSessions(all, "", n)` equals the `n` newest sessions. *Validates: 4.1*
5. **Tab filtering.** For `tab ≠ "all"`, every group returned by `buildResults` has the tab's key. For `"all"`, group keys are a subsequence of `["sessions","files","actions"]`. *Validates: 3.2, 3.3*
6. **No empty groups.** Every group from `buildResults` has at least one item, a message, or (Files only) a pending request, so the loading mark has a heading to sit on. *Validates: 3.2*
7. **Wrapping.** For `count > 0`, `moveActive` stays in `[0, count)`, and applying `+1` then `-1` returns the start. `nextTab` applied three times with the same step returns the start. *Validates: 7.2, 3.4*

## Testing strategy

- `logic.test.ts`: examples for each `buildResults` rule, the no-session and error messages, and action filtering by keyword.
- `logic.property.test.ts`: the properties above.
- `search-modal.test.tsx` (jsdom, the pattern of `test/shell.test.tsx`):
  - Mod+K opens with focus in the field; Escape closes and returns focus.
  - Typing filters sessions; Down + Enter navigates to the second session.
  - Mod+Right moves All → Sessions → Files → All.
  - With a session route, typing calls `client.fs.find` once after 150 ms, and a file click calls `dock.openFile`.
  - Without a session, the Files tab shows the message and makes no request.
- `shortcuts.test.ts`: Mod+K → `"search"`.
- `test/shell.test.tsx`: Window_Bar Home and Mod+B navigate to `/projects`; Window_Bar Search opens the modal and the route does not change.

## Future work

- File search outside a session, which needs a project-level find route and a file viewer that works without a session.
- Searching message text, which needs a server-side index.
