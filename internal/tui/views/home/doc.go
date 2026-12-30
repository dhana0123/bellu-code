// Package home is the Home_View of the terminal UI (Requirement 3): logo,
// prompt, project path, version, recent sessions of the current project, and
// the provider and setup notices.
//
// Wiring: build a Controller with NewController, call Controller.Register on
// the app.Runner (it installs the effect handler that creates a session and
// sends the first prompt, and the hook that reports session list failures),
// then call Register on the app.Registry. The root model owns routing; this
// package only returns messages and effects.
//
// The prompt is a composer.Input owned by the view, so its text and cursor
// survive resizes and route changes (the view instance outlives both).
// Keys: Enter sends (or opens the selected session while the prompt is
// empty), Up and Down move the selection when the prompt cannot move its
// cursor, Ctrl+O runs the provider or setup action, Ctrl+R reloads the list.
package home
