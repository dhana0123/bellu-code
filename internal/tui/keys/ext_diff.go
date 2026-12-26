package keys

// Diff_Viewer actions (Requirement 21.31 to 21.40).
const (
	ActDiffOpen       Action = "diff.open"
	ActDiffHunkNext   Action = "diff.hunk.next"
	ActDiffHunkPrev   Action = "diff.hunk.prev"
	ActDiffFileNext   Action = "diff.file.next"
	ActDiffFilePrev   Action = "diff.file.prev"
	ActDiffDown       Action = "diff.scroll.down"
	ActDiffUp         Action = "diff.scroll.up"
	ActDiffPageDown   Action = "diff.scroll.page_down"
	ActDiffPageUp     Action = "diff.scroll.page_up"
	ActDiffHalfDown   Action = "diff.scroll.half_down"
	ActDiffHalfUp     Action = "diff.scroll.half_up"
	ActDiffFirst      Action = "diff.scroll.first"
	ActDiffLast       Action = "diff.scroll.last"
	ActDiffToggleView Action = "diff.view.toggle"
	ActDiffToggleTree Action = "diff.tree.toggle"
	ActDiffSingle     Action = "diff.single.toggle"
	ActDiffSource     Action = "diff.source.switch"
	ActDiffFullscreen Action = "diff.fullscreen"
	ActDiffMark       Action = "diff.review.mark"
	ActDiffMenu       Action = "diff.file.menu"
	ActDiffReload     Action = "diff.reload"
	ActDiffHelp       Action = "diff.help"
	ActDiffClose      Action = "diff.close"
)

// CtxDiff is the context of the Diff_Viewer keys. The root runs a context
// binding only for the Home_View and the Session_View, so the Diff_Viewer
// looks its keys up itself with Resolved.Lookup(CtxDiff, ...). That keeps the
// plain letters (`n`, `p`, `m`, `[`) from ever reaching the Composer.
const CtxDiff Context = "diff"

func init() {
	d := func(id Action, title, key string, fb ...string) ExtAction {
		return ExtAction{ID: id, Title: title, Ctx: CtxDiff, Key: key, Fallbacks: fb, Hidden: true}
	}
	RegisterGroup("diff", []ExtAction{
		{ID: ActDiffOpen, Title: "Open the diff viewer", Ctx: CtxGlobal, Key: "<leader>V"},
		d(ActDiffHunkNext, "Diff viewer: next hunk", "]"),
		d(ActDiffHunkPrev, "Diff viewer: previous hunk", "["),
		d(ActDiffFileNext, "Diff viewer: next file", "n", "alt+down"),
		d(ActDiffFilePrev, "Diff viewer: previous file", "p", "alt+up"),
		d(ActDiffDown, "Diff viewer: scroll down one line", "j", "down"),
		d(ActDiffUp, "Diff viewer: scroll up one line", "k", "up"),
		d(ActDiffPageDown, "Diff viewer: scroll down one page", "pgdn", "space"),
		d(ActDiffPageUp, "Diff viewer: scroll up one page", "pgup", "b"),
		d(ActDiffHalfDown, "Diff viewer: scroll down half a page", "ctrl+d"),
		d(ActDiffHalfUp, "Diff viewer: scroll up half a page", "ctrl+u"),
		d(ActDiffFirst, "Diff viewer: go to the start", "g g", "home"),
		d(ActDiffLast, "Diff viewer: go to the end", "G", "end"),
		d(ActDiffToggleView, "Diff viewer: switch unified and split", "v"),
		d(ActDiffToggleTree, "Diff viewer: show or hide the file tree", "t"),
		d(ActDiffSingle, "Diff viewer: selected file or all files", "s"),
		d(ActDiffSource, "Diff viewer: switch source", "o"),
		d(ActDiffFullscreen, "Diff viewer: full screen", "f"),
		d(ActDiffMark, "Diff viewer: mark the file as reviewed", "m"),
		d(ActDiffMenu, "Diff viewer: file menu", "."),
		d(ActDiffReload, "Diff viewer: reload the files", "r"),
		d(ActDiffHelp, "Diff viewer: show the keys", "?"),
		d(ActDiffClose, "Diff viewer: close", "esc", "q"),
	})
}
