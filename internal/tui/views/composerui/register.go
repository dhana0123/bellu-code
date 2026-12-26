package composerui

import (
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/composer"
)

// PrefOptions reads the composer preferences from the state.
func PrefOptions(env app.Env) composer.Options {
	return composer.Options{
		PasteSummary: env.State.Prefs.Bool("paste_summary"),
		FileContext:  env.State.Prefs.Bool("file_context"),
	}
}

func init() {
	// Keep the Composer in step with `tui.paste_summary` and `tui.file_context`
	// (Requirements 21.58 and 21.59). The handler only reads; it never consumes
	// a message.
	app.RegisterMsgHandler("composerui.prefs", -1000, func(_ *app.Model, env app.Env, _ any) (app.Outcome, bool) {
		composer.SetOptions(PrefOptions(env))
		return app.Outcome{}, false
	})
}
