package app

import (
	"context"
	"runtime"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/term"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/views/panels"
)

// The Diff_Viewer file menu action (Requirement 22.54) is run by the
// Diff_Viewer view like the other Diff_Viewer actions, so it is listed here.
// The right mouse button on a file opens the same menu at the pointer, and the
// effects of its entries (copy path, open file) run here.

// FileOpener opens a file with the platform opener. Tests replace it.
var FileOpener = func(path string) error {
	return term.OpenPath(term.OpenEnv{GOOS: runtime.GOOS}, path)
}

func init() {
	KeyMachineActions = append(KeyMachineActions, keys.ActDiffMenu)
	RegisterMsgHandler("diffmenu.mouse", -400, diffMenuMouse)
	RegisterEffect(panels.EffDiffCopyPath, func(_ context.Context, r *Runner, e store.Effect) []any {
		if err := CopyText(e.Args["path"]); err != nil {
			return []any{r.pathToast(store.ToastError, "Copy failed: "+err.Error())}
		}
		return []any{r.pathToast(store.ToastSuccess, "Path copied to clipboard")}
	})
	RegisterEffect(panels.EffDiffOpenFile, func(_ context.Context, r *Runner, e store.Effect) []any {
		if err := FileOpener(e.Args["path"]); err != nil {
			return []any{r.pathToast(store.ToastError, "Could not open the file: "+err.Error())}
		}
		return nil
	})
}

// diffMenuMouse turns a right click inside the Diff_Viewer body into a
// panels.DiffMenuPointer for the viewer. The coordinates become relative to the
// view, as for a left click.
func diffMenuMouse(m *Model, _ Env, msg any) (Outcome, bool) {
	c, ok := msg.(tea.MouseClickMsg)
	if !ok {
		return Outcome{}, false
	}
	mm := tea.Mouse(c)
	if mm.Button != tea.MouseRight || mm.Mod != 0 {
		return Outcome{}, false
	}
	r := m.st.Route
	if r.Kind != store.RoutePage || r.Page != "diff" || len(m.live) > 0 || !m.st.Prefs.Mouse || m.size().Show() {
		return Outcome{}, false
	}
	lay := m.layout()
	ev := dialogs.Mouse{X: mm.X, Y: mm.Y}
	if ev.Y < lay.Body.Y || ev.Y >= lay.Body.Y+lay.Body.H {
		return Outcome{}, true
	}
	ev.Y -= lay.Body.Y
	if !m.insetMouse(lay, &ev) {
		return Outcome{}, true
	}
	if sh := m.stripH(lay); sh > 0 {
		if ev.Y < sh {
			return Outcome{}, true
		}
		ev.Y -= sh
	}
	return Outcome{Msgs: []any{panels.DiffMenuPointer{X: ev.X, Y: ev.Y}}}, true
}
