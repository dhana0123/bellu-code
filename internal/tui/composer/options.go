package composer

import "sync/atomic"

// Options are the Composer preferences that change how text is inserted.
// The app copies them from the `tui.paste_summary` and `tui.file_context`
// preferences, so the Composer needs no access to the preferences.
type Options struct {
	// PasteSummary collapses pasted text over PasteChipMinLines lines into a
	// paste chip. Off inserts the text verbatim (Requirement 21.58).
	PasteSummary bool
	// FileContext makes an accepted @ file mention a chip that is sent as a
	// file part. Off inserts the path as plain text (Requirement 21.59).
	FileContext bool
}

// DefaultOptions has both preferences on, which is their default.
var DefaultOptions = Options{PasteSummary: true, FileContext: true}

var (
	noPasteSummary atomic.Bool // zero value keeps the default (on)
	noFileContext  atomic.Bool
)

// SetOptions applies the preferences.
func SetOptions(o Options) {
	noPasteSummary.Store(!o.PasteSummary)
	noFileContext.Store(!o.FileContext)
}

// CurrentOptions returns the preferences in effect.
func CurrentOptions() Options {
	return Options{PasteSummary: !noPasteSummary.Load(), FileContext: !noFileContext.Load()}
}
