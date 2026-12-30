package main

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// tuiThemesSubdir is the folder of the custom themes inside the Bellu Code data
// directory: <data dir>/tui/themes (Requirement 2.9). Each *.json file in the
// Bellu_Theme schema is one theme.
var tuiThemesSubdir = []string{"tui", "themes"}

// tuiThemes holds the custom themes found at start.
type tuiThemes struct {
	byName   map[string]*theme.Theme
	failures []theme.LoadFailure
}

// tuiThemesDir returns the themes folder under the data directory, or "" when
// the data directory is unknown.
func tuiThemesDir(dataDir string) string {
	if dataDir == "" {
		return ""
	}
	return filepath.Join(append([]string{dataDir}, tuiThemesSubdir...)...)
}

// reservedThemeName reports whether a custom theme may not take the name: the
// theme dialog already lists the built-in Bellu and Terminal themes.
func reservedThemeName(name string) bool {
	return strings.EqualFold(name, "bellu") || strings.EqualFold(name, theme.TerminalThemeName)
}

// loadTUIThemes loads every custom theme of dir. A missing folder yields none.
// A file that cannot be read, is not valid JSON, has a token that is not a
// valid hex color, or takes a reserved name is a failure named after the file
// (Requirements 2.11 and 21.105).
func loadTUIThemes(dir string) *tuiThemes {
	t := &tuiThemes{byName: map[string]*theme.Theme{}}
	if dir == "" {
		return t
	}
	themes, paths, errs := theme.LoadDir(dir)
	for _, th := range themes {
		if reservedThemeName(th.Name) {
			t.failures = append(t.failures, theme.LoadFailure{
				Name: fileLabel(paths[th.Name]),
				Err:  "theme file " + paths[th.Name] + ": the name " + th.Name + " is taken by a built-in theme",
			})
			continue
		}
		t.byName[th.Name] = th
	}
	for _, err := range errs {
		t.failures = append(t.failures, theme.LoadFailure{Name: failedThemeName(err), Err: err.Error()})
	}
	sort.SliceStable(t.failures, func(i, j int) bool { return t.failures[i].Name < t.failures[j].Name })
	return t
}

// fileLabel is the file name without its folder and .json extension.
func fileLabel(path string) string {
	b := filepath.Base(path)
	return strings.TrimSuffix(b, filepath.Ext(b))
}

// failedThemeName names a failed theme after its file.
func failedThemeName(err error) string {
	if fe, ok := err.(*theme.FileError); ok {
		return fileLabel(fe.File)
	}
	return "theme"
}

// Names returns the names of the custom themes that loaded, sorted.
func (t *tuiThemes) Names() []string {
	if t == nil {
		return nil
	}
	out := make([]string, 0, len(t.byName))
	for n := range t.byName {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Lookup returns the custom theme of that name, or nil.
func (t *tuiThemes) Lookup(name string) *theme.Theme {
	if t == nil {
		return nil
	}
	return t.byName[name]
}

// Failures returns the custom themes that failed to load.
func (t *tuiThemes) Failures() []theme.LoadFailure {
	if t == nil {
		return nil
	}
	return append([]theme.LoadFailure(nil), t.failures...)
}

// startMessages returns one ThemeLoadFailed per failed theme, which the TUI
// shows as the error toast and lists in the theme dialog.
func (t *tuiThemes) startMessages() []any {
	var out []any
	for _, f := range t.Failures() {
		out = append(out, app.ThemeLoadFailed{Failure: f})
	}
	return out
}

// loadThemes loads the custom themes of the data directory into the launch and
// queues one ThemeLoadFailed per failed file for the first frame.
func (l *tuiLaunch) loadThemes() {
	l.Themes = loadTUIThemes(tuiThemesDir(l.DataDir))
	l.Start = append(l.Start, l.Themes.startMessages()...)
}
