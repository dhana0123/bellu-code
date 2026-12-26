package app

import (
	"context"
	"runtime"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/term"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// PathOpener opens a folder with the platform opener. Tests replace it.
var PathOpener = func(path string) error {
	return term.OpenPath(term.OpenEnv{GOOS: runtime.GOOS}, path)
}

func init() {
	RegisterEffect(dialogs.EffCopyPath, func(_ context.Context, r *Runner, e store.Effect) []any {
		if err := CopyText(e.Args["path"]); err != nil {
			return []any{r.pathToast(store.ToastError, "Copy failed: "+err.Error())}
		}
		return []any{r.pathToast(store.ToastSuccess, "Path copied to clipboard")}
	})
	RegisterEffect(dialogs.EffOpenPath, func(_ context.Context, r *Runner, e store.Effect) []any {
		if err := PathOpener(e.Args["path"]); err != nil {
			return []any{r.pathToast(store.ToastError, "Could not open the folder: "+err.Error())}
		}
		return nil
	})
}

func (r *Runner) pathToast(level store.ToastLevel, text string) store.Msg {
	return store.ToastShown{Level: level, Text: store.ErrorToastText(text), At: r.now()}
}
