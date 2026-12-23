# Requirements Document

## Introduction

This feature changes two things in the Bellu_App shell, used in the desktop app and in a browser.

1. **Home goes to Projects.** Every Home control (the window bar button, the native View menu item and the Mod+B shortcut) opens the Projects page (`/projects`), as the sidebar's House button already does. New Session keeps opening the composer at `/`.
2. **Search opens a modal.** Today Search moves to the Home screen and focuses its prompt. Instead it opens a Search_Modal over the current screen. The modal finds sessions, files and actions, with the tabs All, Projects and Sessions, plus Files while a session is open. The reference is the command palette in the screenshot the user attached: a search field, filter tabs, then grouped results ("Chats", "Agent", "Mode") with shortcut hints on the right.

All the work is in `web/packages/app` and `web/packages/ui`, plus the desktop native menu labels in `desktop/src/main/menu.ts`. The server is not changed: sessions come from the session list the shell already loads, and files come from the existing `GET /api/session/{id}/find`.

## Glossary

- **Bellu_App**: The SolidJS web app in `web/packages/app`, run in a browser or in the desktop app.
- **Shell**: The root layout `shell/shell.tsx`: window bar, sidebar, top bar and routed screen.
- **Window_Bar**: The desktop top bar in `shell/app-menu.tsx` (Windows and Linux, modern menu style), with the menu, sidebar, Search, Home, Back and Forward buttons.
- **Home_Action**: The `"home"` web action and the `"home"` shortcut action.
- **Search_Action**: The `"search"` web action and the `"search"` shortcut action.
- **Search_Modal**: The new dialog that lists Results for a Query.
- **Query**: The text typed in the Search_Modal field, trimmed.
- **Tab**: One of All, Sessions or Files. All is the default.
- **Result**: One row in the Search_Modal: a Session_Result, a File_Result or an Action_Result.
- **Session_Result**: A session from the Shell's session list.
- **File_Result**: A path returned by `client.fs.find` for the Current_Session.
- **Action_Result**: A shell command, such as Go Back or Open Settings, with an optional shortcut hint.
- **Current_Session**: The session whose screen is open (`/session/:id`). There is none on other screens.
- **Active_Result**: The highlighted Result that Enter opens.
- **Project_Result**: A project that is not missing, from the Shell's project list.

## Requirements

### Requirement 1: Home opens Projects

**User Story:** As a Bellu Code user, I want Home to show my projects, so that I land on the same page from every Home control.

#### Acceptance Criteria

1. WHEN the user selects the Window_Bar Home button, THE Shell SHALL navigate to `/projects`.
2. WHEN the desktop app sends the Home_Action from the native View menu, THE Shell SHALL navigate to `/projects`.
3. WHEN the user presses Mod+B, THE Shell SHALL navigate to `/projects`.
4. WHEN the user selects New Session from any menu, THE Shell SHALL navigate to `/`.
5. THE Window_Bar Home button SHALL have the label and tooltip "Projects".
6. WHILE the current route is `/projects`, THE Window_Bar Home button SHALL show the pressed state with `aria-current="page"`.

### Requirement 2: Opening and closing the Search_Modal

**User Story:** As a Bellu Code user, I want Search to open over my current screen, so that I can find something without losing my place.

#### Acceptance Criteria

1. WHEN the user selects the Window_Bar Search button, the sidebar Search button or the native Search menu item, THE Shell SHALL open the Search_Modal and SHALL NOT change the route.
2. WHEN the user presses Mod+K or Mod+Shift+F, THE Shell SHALL open the Search_Modal.
3. WHEN the Search_Action fires while the Search_Modal is open, THE Shell SHALL keep it open and focus its field.
4. WHEN the Search_Modal opens, THE Search_Modal SHALL show an empty field with focus, the placeholder "Search sessions, files, and actions…", and the All Tab selected.
5. WHEN the user presses Escape, clicks outside the modal or opens a Result, THE Search_Modal SHALL close.
6. WHEN the Search_Modal closes without opening a Result, THE Shell SHALL return focus to the element that had it before the modal opened.
7. WHILE a text field outside the Search_Modal has focus, THE Shell SHALL still open the Search_Modal on Mod+K.

### Requirement 3: Tabs

**User Story:** As a Bellu Code user, I want to narrow results to sessions or files, so that a long list does not hide what I want.

#### Acceptance Criteria

1. THE Search_Modal SHALL show the Tabs All, Projects and Sessions below the field, and the Tab Files only while there is a Current_Session.
2. WHILE the All Tab is selected, THE Search_Modal SHALL show the groups Projects, Sessions, Files (only in a session) and Actions, in that order, each with a heading, and SHALL leave out a group with no Results.
3. WHILE the Projects, Sessions or Files Tab is selected, THE Search_Modal SHALL show only that group.
4. WHEN the user presses Mod+Left or Mod+Right inside the Search_Modal, THE Search_Modal SHALL select the previous or next Tab, wrapping at the ends.
5. THE Search_Modal SHALL show the hint "Mod+← Mod+→" at the end of the Tab row.
6. WHEN the Tab changes, THE Search_Modal SHALL keep the Query and make the first Result the Active_Result.

### Requirement 4a: Project results

**User Story:** As a Bellu Code user, I want to find a project by name, so that I can start work in it.

#### Acceptance Criteria

1. WHILE the Query is empty, THE Search_Modal SHALL list the 8 most recently used projects in the All Tab and 50 in the Projects Tab.
2. WHILE the Query is not empty, THE Search_Modal SHALL list the projects whose name or folder contains every word of the Query, ignoring case, name-prefix matches first, then most recently used.
3. THE Project_Result row SHALL show a folder icon, the name, the folder dimmed, and the age of its last activity.
4. WHEN the user opens a Project_Result, THE Shell SHALL select that project for the Home composer, as New session in that project does, and show the Home composer.

### Requirement 4: Session results

**User Story:** As a Bellu Code user, I want to find a session by its title, so that I can return to past work.

#### Acceptance Criteria

1. WHILE the Query is empty, THE Search_Modal SHALL list the 8 most recently updated sessions in the All Tab and the 50 most recent in the Sessions Tab.
2. WHILE the Query is not empty, THE Search_Modal SHALL list the sessions whose title, or project name, contains every whitespace-separated word of the Query, ignoring case.
3. THE Search_Modal SHALL order matching sessions with title-prefix matches first, then by update time, newest first.
4. THE Session_Result row SHALL show the session title (or "Untitled"), the project name, and the age in the format of the sidebar (`compactAge`).
5. WHEN the user opens a Session_Result, THE Shell SHALL navigate to `/session/{id}`.
6. THE Search_Modal SHALL NOT list sessions hidden from the sidebar differently from other sessions; hidden sessions are searchable.

### Requirement 5: File results

**User Story:** As a Bellu Code user, I want to find a file in the session I am working in, so that I can open it in the dock.

#### Acceptance Criteria

1. WHILE there is a Current_Session and the Query is not empty, THE Search_Modal SHALL request `client.fs.find(currentSessionId, { query, limit })` with limit 8 in the All Tab and 50 in the Files Tab.
2. THE Search_Modal SHALL wait 150 ms after the last keystroke before requesting files, and SHALL ignore a response for a Query that is no longer current.
3. WHILE a file request is pending, THE Search_Modal SHALL keep showing the previous File_Results and SHALL show a loading mark beside the Files heading.
4. WHILE there is no Current_Session, THE Search_Modal SHALL NOT search files, SHALL leave out the Files group and the Files Tab, and SHALL make no file request.
5. IF the file request fails, THEN THE Search_Modal SHALL show "Could not search files" in the Files group and SHALL keep the other groups.
6. THE File_Result row SHALL show the file name and, dimmed, its folder path.
7. WHEN the user opens a File_Result, THE Shell SHALL open the right dock if it is closed and show the file in its file tab.

### Requirement 6: Action results

**User Story:** As a Bellu Code user, I want to run shell commands from the keyboard, so that I do not hunt for buttons.

#### Acceptance Criteria

1. THE Search_Modal SHALL offer these Action_Results: New Session, Projects, Go Back, Go Forward, Toggle Sidebar, Findings, Scanners, BOM, Customize, Settings; and, in the desktop app only, Open Folder and New Window.
2. THE Action_Result row SHALL show an icon, the label and, where one exists, the shortcut as Kbd keys for the current platform.
3. WHILE the Query is empty, THE All Tab SHALL list all Action_Results.
4. WHILE the Query is not empty, THE Search_Modal SHALL list the Action_Results whose label or keywords contain the Query, ignoring case.
5. WHEN the user opens an Action_Result, THE Shell SHALL run the same handler as the matching menu item or button.

### Requirement 7: Keyboard and pointer

**User Story:** As a Bellu Code user, I want to pick a result with the keyboard or the mouse.

#### Acceptance Criteria

1. WHEN the Results change, THE Search_Modal SHALL make the first Result the Active_Result.
2. WHEN the user presses Down or Up, THE Search_Modal SHALL move the Active_Result to the next or previous Result across groups, wrapping at the ends, and SHALL scroll it into view.
3. WHEN the user presses Enter, THE Search_Modal SHALL open the Active_Result.
4. WHEN the pointer moves over a Result, THE Search_Modal SHALL make it the Active_Result.
5. WHEN the user clicks a Result, THE Search_Modal SHALL open it.
6. THE Search_Modal SHALL use the listbox pattern: the field has `role="combobox"` with `aria-activedescendant` naming the Active_Result, and each Result has `role="option"`.
7. WHILE no group has a Result, THE Search_Modal SHALL show "No results for "{Query}"".

### Requirement 8: Look

**User Story:** As a Bellu Code user, I want the search modal to match the app.

#### Acceptance Criteria

1. THE Search_Modal SHALL be 560 px wide at most, placed 15% from the top of the window, with a list at most 400 px tall that scrolls.
2. THE Search_Modal SHALL use the app tokens: `bg-layer-1`, `border-hairline`, `shadow-float`, 13 px rows 32 px tall, group headings in 12 px `text-muted-foreground`, and the Active_Result in `bg-selected`.
3. THE Search_Modal SHALL separate the field from the Tabs with a hairline.
4. WHERE the user prefers reduced motion, THE Search_Modal SHALL open and close without animation.
