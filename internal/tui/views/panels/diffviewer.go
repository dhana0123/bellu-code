package panels

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/timeline"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// The Diff_Viewer (Requirements 21.31 to 21.40) is a Route_Screen. It cannot
// import views/app, so it speaks in dialogs.Env, dialogs.Key and DiffOutcome;
// views/routes/diff.go adapts it to app.View and registers it as page `diff`.

// Diff_Viewer effect and dialog kinds.
const (
	// EffDiffLoad loads the changed files; args: session_id, source ("session"
	// or "last"), message_id (empty for the whole session), req.
	EffDiffLoad store.EffectKind = "panel.diff.load"
	// KindDiffHelp is the dialog that lists the Diff_Viewer keys.
	KindDiffHelp store.DialogKind = "panel.diff.help"
)

// Messages shown by the Diff_Viewer.
const (
	DiffLoadingText = "Loading the changed files…"
	DiffNoFilesText = "No changes: this source has no changed files."
	DiffNoTurnText  = "No turn yet: send a prompt first."
)

// DiffSource is where the Diff_Viewer reads its files from.
type DiffSource int

// Sources of the Diff_Viewer.
const (
	SourceSession  DiffSource = iota // all changes of the session
	SourceLastTurn                   // the changes of the last user message
)

// Label is the name shown in the header.
func (s DiffSource) Label() string {
	if s == SourceLastTurn {
		return "Last turn"
	}
	return "Session"
}

// Key is the source name in effect arguments and Review_Mark keys.
func (s DiffSource) Key() string {
	if s == SourceLastTurn {
		return "last"
	}
	return "session"
}

// DiffEnter tells the viewer that its route was opened for a session.
type DiffEnter struct{ Session string }

// DiffLoaded is the answer of an EffDiffLoad request.
type DiffLoaded struct {
	Session string
	Source  DiffSource
	Req     int
	Files   []wire.FileChange
}

// DiffFailed reports a failed EffDiffLoad request.
type DiffFailed struct {
	Session string
	Source  DiffSource
	Req     int
	Err     string
}

// DiffOutcome is what the viewer asks the root to do: apply Msgs in order, then
// run Effects. The adapter in views/routes turns it into an app.Outcome.
type DiffOutcome struct {
	Msgs    []any
	Effects []store.Effect
}

// diffActions lists the actions of the help Dialog, in display order.
var diffActions = []struct {
	a     keys.Action
	label string
}{
	{keys.ActDiffHunkNext, "next hunk"},
	{keys.ActDiffHunkPrev, "previous hunk"},
	{keys.ActDiffFileNext, "next file"},
	{keys.ActDiffFilePrev, "previous file"},
	{keys.ActDiffDown, "scroll down one line"},
	{keys.ActDiffUp, "scroll up one line"},
	{keys.ActDiffPageDown, "scroll down one page"},
	{keys.ActDiffPageUp, "scroll up one page"},
	{keys.ActDiffHalfDown, "scroll down half a page"},
	{keys.ActDiffHalfUp, "scroll up half a page"},
	{keys.ActDiffFirst, "go to the start"},
	{keys.ActDiffLast, "go to the end"},
	{keys.ActDiffToggleView, "switch unified and split"},
	{keys.ActDiffToggleTree, "show or hide the file tree"},
	{keys.ActDiffSingle, "selected file or all files"},
	{keys.ActDiffSource, "switch source (Session, Last turn)"},
	{keys.ActDiffFullscreen, "full screen"},
	{keys.ActDiffMark, "mark or unmark the file as reviewed"},
	{keys.ActDiffMenu, "file menu: mark, copy path, open file"},
	{keys.ActDiffReload, "reload the files"},
	{keys.ActDiffHelp, "this list"},
	{keys.ActDiffClose, "back to the session"},
}

// DiffOptions configures NewDiffViewer.
type DiffOptions struct {
	// Profile styles the screen; the zero value loads the Bellu theme.
	Profile theme.Profile
	// Marks holds the Review_Marks; nil uses timeline.Marks.
	Marks *timeline.ReviewMarks
}

// DiffViewer is the state of the Diff_Viewer screen. The root calls it from one
// goroutine.
type DiffViewer struct {
	prof theme.Profile
	// launch is the theme the viewer started with, used when the state holds no
	// other one.
	launch *theme.Theme
	// wrap is the diff_wrap preference of the last Render (Requirement 21.123).
	wrap  bool
	marks *timeline.ReviewMarks

	session string
	source  DiffSource
	files   []wire.FileChange
	tree    []TreeRow
	order   []int // file indexes in tree order
	sel     int   // selected file, -1 when none
	keep    string
	loading bool
	loaded  bool
	noTurn  bool
	err     string
	req     int

	top       int
	splitSet  bool
	split     bool
	hideTree  bool
	all       bool // false: only the selected file
	full      bool
	rev       int
	vh        int // diff area height of the last Render
	lastW     int // terminal width of the last Render
	tw        int // tree width of the last Render
	bodyY     int // first body row of the last Render
	treeTop   int
	menu      *diffMenu       // the file menu (Requirements 22.54, 22.55)
	seq       keys.SeqPending // chords of a Key_Sequence that waits for its next chord
	cacheKey  contentKey
	cacheOK   bool
	cacheData diffContent
}

type contentKey struct {
	dw, sel, rev int
	split, all   bool
}

type diffContent struct {
	rows   []string
	hunks  []int
	starts map[int]int // file index -> first row
}

// NewDiffViewer returns an empty viewer.
func NewDiffViewer(o DiffOptions) *DiffViewer {
	v := &DiffViewer{prof: o.Profile, marks: o.Marks, sel: -1}
	if v.marks == nil {
		v.marks = timeline.Marks
	}
	if v.prof.Theme == nil && !v.prof.NoColor {
		if th, err := theme.Bellu(); err == nil {
			v.prof = theme.Profile{Theme: th, Mode: theme.Dark, Depth: theme.Truecolor}
		} else {
			v.prof.NoColor = true
		}
	}
	if theme.NoColor(os.Getenv) {
		v.prof.NoColor = true
	}
	v.launch = v.prof.Theme
	return v
}

// ---- accessors, for tests ----

// Session returns the session the viewer shows.
func (v *DiffViewer) Session() string { return v.session }

// Source returns the active source.
func (v *DiffViewer) Source() DiffSource { return v.source }

// Top returns the first visible row of the diff area.
func (v *DiffViewer) Top() int { return v.top }

// Selected returns the path of the selected file, "" when none.
func (v *DiffViewer) Selected() string {
	if v.sel < 0 || v.sel >= len(v.files) {
		return ""
	}
	return v.files[v.sel].Path
}

// Files returns the paths of the loaded files in tree order.
func (v *DiffViewer) Files() []string {
	out := make([]string, 0, len(v.order))
	for _, i := range v.order {
		out = append(out, v.files[i].Path)
	}
	return out
}

// Loading reports whether a request is out.
func (v *DiffViewer) Loading() bool { return v.loading }

// Error returns the error line, "" when the last request worked.
func (v *DiffViewer) Error() string { return v.err }

// TreeShown reports whether the file tree is shown.
func (v *DiffViewer) TreeShown() bool { return !v.hideTree }

// AllFiles reports whether the diff area shows every file.
func (v *DiffViewer) AllFiles() bool { return v.all }

// FullScreen reports whether the diff fills the whole area.
func (v *DiffViewer) FullScreen() bool { return v.full }

// Split reports whether the diff is drawn split at a terminal width of w.
func (v *DiffViewer) Split(w int) bool {
	if v.splitSet {
		return v.split
	}
	return timeline.IsSplitDiff(w)
}

// Marked returns how many files have a Review_Mark and how many files there are.
func (v *DiffViewer) Marked() (marked, total int) {
	fs := make([]timeline.ReviewFile, len(v.files))
	for i, f := range v.files {
		fs[i] = timeline.ReviewFile{Path: f.Path, Text: diffText(f)}
	}
	return v.marks.Count(v.session, v.source.Key(), fs), len(v.files)
}

func (v *DiffViewer) isMarked(f wire.FileChange) bool {
	return v.marks.Marked(v.reviewKey(f), diffText(f))
}

func (v *DiffViewer) reviewKey(f wire.FileChange) timeline.ReviewKey {
	return timeline.ReviewKey{Session: v.session, Source: v.source.Key(), Path: f.Path}
}

// diffText is the text a Review_Mark is bound to: the patch, or for a file
// without a patch (binary) its status and counts.
func diffText(f wire.FileChange) string {
	if f.Patch != "" {
		return f.Patch
	}
	return fmt.Sprintf("%s\x00%d\x00%d\x00%t", f.Status, f.Additions, f.Deletions, f.Binary)
}

// ---- loading ----

// Enter opens the viewer for a session and asks for its files.
func (v *DiffViewer) Enter(env dialogs.Env, session string) DiffOutcome {
	if session != v.session {
		v.session = session
		v.source = SourceSession
		v.keep = ""
	} else {
		v.keepSelected()
	}
	v.top, v.full = 0, false
	return v.load(env)
}

// keepSelected remembers the selected path for the next file list.
func (v *DiffViewer) keepSelected() {
	if p := v.Selected(); p != "" {
		v.keep = p
	}
}

func (v *DiffViewer) load(env dialogs.Env) DiffOutcome {
	v.req++
	v.err, v.noTurn, v.rev = "", false, v.rev+1
	if v.session == "" {
		v.loading, v.loaded = false, true
		v.setFiles(nil)
		return DiffOutcome{}
	}
	mid := ""
	if v.source == SourceLastTurn {
		if mid = lastUserMessage(env.State, v.session); mid == "" {
			v.loading, v.loaded, v.noTurn = false, true, true
			v.setFiles(nil)
			return DiffOutcome{}
		}
	}
	v.loading = true
	return DiffOutcome{Effects: []store.Effect{store.NewEffect(EffDiffLoad,
		"session_id", v.session, "source", v.source.Key(), "message_id", mid, "req", strconv.Itoa(v.req))}}
}

// lastUserMessage returns the id of the newest user message of the session.
func lastUserMessage(st store.State, session string) string {
	ss := st.Sessions[session]
	if ss == nil {
		return ""
	}
	for i := len(ss.Order) - 1; i >= 0; i-- {
		if ms := ss.Messages[ss.Order[i]]; ms != nil && ms.Meta.Role == "user" && !ms.Meta.Synthetic {
			return ss.Order[i]
		}
	}
	return ""
}

// setFiles installs a file list. The selected path stays selected when the new
// list holds it; otherwise the first file of the tree is selected.
func (v *DiffViewer) setFiles(files []wire.FileChange) {
	prev := v.keep
	if prev == "" {
		prev = v.Selected()
	}
	if len(files) > 0 {
		v.keep = "" // an empty answer keeps the path for the next source
	}
	v.files = files
	v.menu = nil
	v.seq.Reset()
	v.tree, v.order = BuildDiffTree(files)
	v.rev++
	v.sel = -1
	for _, i := range v.order {
		if files[i].Path == prev {
			v.sel = i
		}
	}
	if v.sel < 0 {
		if len(v.order) > 0 {
			v.sel = v.order[0]
		}
		v.top = 0
	}
	v.clampTop()
}

// Message handles the answers of the load effect and DiffEnter.
func (v *DiffViewer) Message(env dialogs.Env, msg any) DiffOutcome {
	switch m := msg.(type) {
	case DiffEnter:
		return v.Enter(env, m.Session)
	case DiffMenuPointer:
		v.seq.Reset()
		v.rightClick(env, m.X, m.Y)
	case DiffLoaded:
		if m.Session != v.session || m.Source != v.source || m.Req != v.req {
			return DiffOutcome{}
		}
		v.loading, v.loaded, v.err = false, true, ""
		v.setFiles(m.Files)
	case DiffFailed:
		if m.Session != v.session || m.Source != v.source || m.Req != v.req {
			return DiffOutcome{}
		}
		v.loading, v.err = false, m.Err
	}
	return DiffOutcome{}
}

// ---- keys ----

// Key handles a key the root did not run as a shortcut. The Diff_Viewer keys
// live in keys.CtxDiff, which the root does not search, so the viewer looks
// them up here.
func (v *DiffViewer) Key(env dialogs.Env, k dialogs.Key) DiffOutcome {
	if k.Chord.Key == "" {
		return DiffOutcome{}
	}
	if v.menu != nil {
		v.seq.Reset()
		return v.menuKey(env, k)
	}
	// A chord that starts a Key_Sequence of this context waits for the next
	// one; a chord that continues none is handled alone (Requirement 22.57).
	switch kind, a := v.seq.Feed(env.Keys, keys.CtxDiff, env.Now, k.Chord); kind {
	case keys.Prefix:
		return DiffOutcome{}
	case keys.Exact:
		out, _ := v.Action(env, a)
		return out
	}
	a, ok := env.Keys.Lookup(keys.CtxDiff, keys.KeySeq{Chord: k.Chord})
	if !ok {
		return DiffOutcome{}
	}
	out, _ := v.Action(env, a)
	return out
}

// SeqPending returns the chords of a Key_Sequence that waits for its next
// chord at now, and the keys that continue it, for the Which_Key_Panel line of
// the footer.
func (v *DiffViewer) SeqPending(env dialogs.Env) ([]keys.Chord, []keys.Completion) {
	if !v.seq.Active(keys.CtxDiff, env.Now) {
		return nil, nil
	}
	c := v.seq.Chords()
	return c, env.Keys.SeqContinuations(keys.CtxDiff, c)
}

// Action runs a Diff_Viewer action. The root also forwards the global up and
// down keys (the history actions) here, because the Diff_Viewer has no Composer.
func (v *DiffViewer) Action(env dialogs.Env, a keys.Action) (DiffOutcome, bool) {
	switch a {
	case keys.ActHistoryPrev, keys.ActDiffUp:
		v.scroll(-1)
	case keys.ActHistoryNext, keys.ActDiffDown:
		v.scroll(1)
	case keys.ActDiffPageDown:
		v.scroll(max(v.vh, 1))
	case keys.ActDiffPageUp:
		v.scroll(-max(v.vh, 1))
	case keys.ActDiffHalfDown:
		v.scroll(max(v.vh/2, 1))
	case keys.ActDiffHalfUp:
		v.scroll(-max(v.vh/2, 1))
	case keys.ActDiffFirst:
		v.setTop(0)
	case keys.ActDiffLast:
		v.setTop(max(v.rowCount()-v.vh, 0))
	case keys.ActDiffHunkNext:
		v.setTop(timeline.NextHunk(v.top, v.content().hunks, 1))
	case keys.ActDiffHunkPrev:
		v.setTop(timeline.NextHunk(v.top, v.content().hunks, -1))
	case keys.ActDiffFileNext:
		v.moveFile(1)
	case keys.ActDiffFilePrev:
		v.moveFile(-1)
	case keys.ActDiffToggleView:
		v.split, v.splitSet = !v.Split(v.termW()), true
		v.top = 0
	case keys.ActDiffToggleTree:
		v.hideTree = !v.hideTree
	case keys.ActDiffSingle:
		v.all = !v.all
		v.top = 0
		if v.all {
			v.top = v.content().starts[v.sel]
		}
	case keys.ActDiffFullscreen:
		v.full = !v.full
	case keys.ActDiffMark:
		if v.sel >= 0 && v.sel < len(v.files) {
			f := v.files[v.sel]
			v.marks.Toggle(v.reviewKey(f), diffText(f))
			v.rev++
		}
	case keys.ActDiffMenu:
		v.keyMenu(env)
	case keys.ActDiffSource:
		v.source = 1 - v.source
		v.keepSelected()
		return v.load(env), true
	case keys.ActDiffReload:
		v.keepSelected()
		return v.load(env), true
	case keys.ActDiffHelp:
		return DiffOutcome{Msgs: []any{store.DialogOpened{Dialog: store.DialogState{Kind: KindDiffHelp}}}}, true
	case keys.ActDiffClose:
		route := store.Route{Kind: store.RouteHome}
		if v.session != "" {
			route = store.Route{Kind: store.RouteSession, SessionID: v.session}
		}
		return DiffOutcome{Msgs: []any{store.Navigate{Route: route}}}, true
	default:
		return DiffOutcome{}, false
	}
	return DiffOutcome{}, true
}

// Mouse scrolls with the wheel and selects a file with a click in the tree.
func (v *DiffViewer) Mouse(env dialogs.Env, m dialogs.Mouse) DiffOutcome {
	if v.menu != nil && m.Wheel == 0 {
		return v.menuMouse(env, m.X, m.Y)
	}
	switch {
	case m.Wheel != 0:
		v.scroll(3 * m.Wheel)
	case v.tw > 0 && m.X < v.tw && m.Y >= v.bodyY:
		if i := m.Y - v.bodyY + v.treeTop; i >= 0 && i < len(v.tree) && v.tree[i].File >= 0 {
			v.selectFile(v.tree[i].File)
		}
	}
	return DiffOutcome{}
}

func (v *DiffViewer) termW() int { return v.lastW }

func (v *DiffViewer) rowCount() int { return len(v.content().rows) }

func (v *DiffViewer) clampTop() {
	v.top = min(max(v.top, 0), max(v.rowCount()-1, 0))
}

func (v *DiffViewer) setTop(t int) {
	v.top = t
	v.clampTop()
	v.syncSel()
}

func (v *DiffViewer) scroll(d int) { v.setTop(v.top + d) }

// syncSel makes the selection follow the top row while all files are shown.
func (v *DiffViewer) syncSel() {
	if !v.all || len(v.order) == 0 {
		return
	}
	c := v.content()
	cur := v.order[0]
	for _, i := range v.order {
		if c.starts[i] <= v.top {
			cur = i
		}
	}
	if cur != v.sel {
		v.sel = cur
	}
}

func (v *DiffViewer) orderPos() int {
	for p, i := range v.order {
		if i == v.sel {
			return p
		}
	}
	return -1
}

func (v *DiffViewer) moveFile(dir int) {
	p := v.orderPos()
	if p < 0 {
		return
	}
	if np := timeline.NextFile(p, len(v.order), dir); np != p {
		v.selectFile(v.order[np])
	}
}

// selectFile selects file i and shows it from its first line.
func (v *DiffViewer) selectFile(i int) {
	v.sel = i
	v.top = 0
	if v.all {
		v.top = v.content().starts[i]
	}
}

// ---- content ----

func (v *DiffViewer) diffWidth(w int) int {
	if v.full || v.hideTree || w < 50 {
		return w
	}
	return w - v.treeWidth(w) - 1
}

func (v *DiffViewer) treeWidth(w int) int { return min(max(w/4, 22), 40) }

// content returns the rows of the diff area for the width of the last Render.
func (v *DiffViewer) content() diffContent {
	dw := max(v.diffWidth(v.lastW), 1)
	split := v.Split(v.lastW)
	k := contentKey{dw: dw, rev: v.rev, split: split, all: v.all}
	if !v.all {
		k.sel = v.sel
	}
	if v.cacheOK && k == v.cacheKey {
		return v.cacheData
	}
	c := diffContent{starts: map[int]int{}}
	add := func(i int, header bool) {
		f := v.files[i]
		c.starts[i] = len(c.rows)
		if header {
			c.rows = append(c.rows, v.fileHeader(f, dw))
		}
		base := len(c.rows)
		rows, hunks := v.fileRows(f, dw, split)
		c.rows = append(c.rows, rows...)
		for _, h := range hunks {
			c.hunks = append(c.hunks, base+h)
		}
	}
	switch {
	case len(v.files) == 0:
	case v.all:
		for _, i := range v.order {
			add(i, true)
		}
	case v.sel >= 0 && v.sel < len(v.files):
		add(v.sel, false)
	}
	v.cacheKey, v.cacheData, v.cacheOK = k, c, true
	return c
}

func (v *DiffViewer) fileRows(f wire.FileChange, dw int, split bool) (rows []string, hunks []int) {
	switch {
	case f.Binary:
		return []string{BinaryNoDiff}, nil
	case strings.TrimSpace(f.Patch) == "":
		return []string{NoPatch}, nil
	}
	rows, hunks = timeline.RenderDiffRows(f.Patch, dw, split, v.wrap, v.prof)
	for _, h := range hunks {
		if h < len(rows) {
			rows[h] = v.paint("info", false, rows[h])
		}
	}
	return rows, hunks
}

func (v *DiffViewer) fileHeader(f wire.FileChange, dw int) string {
	add, del := fileCounts(f)
	plain := "── " + f.Path + "  " + add + " " + del
	if v.isMarked(f) {
		return v.paint("success", true, "✓ ") + v.paint("text-weak", true, diffFit(strings.TrimSpace(plain), dw-2))
	}
	return v.paint("text-strong", true, diffFit(plain, dw))
}

// ---- drawing ----

// setWidth records the terminal width: the layout and the hunk rows depend on it.
func (v *DiffViewer) setWidth(w int) {
	if w != v.lastW {
		v.lastW = w
		v.cacheOK = false
	}
}

// setProfile follows the light or dark mode of the UI state.
func (v *DiffViewer) setProfile(env dialogs.Env) {
	if w := env.State.Prefs.Bool("diff_wrap"); w != v.wrap {
		v.wrap = w
		v.cacheOK = false
	}
	if v.prof.Theme == nil {
		return
	}
	if c := env.State.Theme.Colors; c != nil && !v.prof.NoColor {
		if c != v.prof.Theme {
			v.prof.Theme = c
			v.cacheOK = false
		}
	} else if v.prof.Theme != v.launch {
		v.prof.Theme = v.launch
		v.cacheOK = false
	}
	mode := theme.Dark
	if env.State.Theme.Mode == "light" {
		mode = theme.Light
	}
	if mode != v.prof.Mode {
		v.prof.Mode = mode
		v.cacheOK = false
	}
}

// paint colors s with a theme token; bold adds SGR 1. Under NO_COLOR only the
// attribute is used.
func (v *DiffViewer) paint(tok theme.Token, bold bool, s string) string {
	if s == "" {
		return s
	}
	var codes []string
	if bold {
		codes = append(codes, "1")
	}
	if !v.prof.NoColor && v.prof.Theme != nil {
		if c, err := v.prof.Theme.Color(v.prof.Mode, tok); err == nil {
			d := v.prof.Depth
			if !d.Valid() {
				d = theme.Truecolor
			}
			q, idx := theme.Quantize(c, d)
			switch d {
			case theme.Color256:
				codes = append(codes, "38;5;"+strconv.Itoa(idx))
			case theme.Color16:
				if idx < 8 {
					codes = append(codes, strconv.Itoa(30+idx))
				} else {
					codes = append(codes, strconv.Itoa(90+idx-8))
				}
			default:
				codes = append(codes, fmt.Sprintf("38;2;%d;%d;%d", q.R, q.G, q.B))
			}
		}
	}
	if len(codes) == 0 {
		return s
	}
	return render.Style("\x1b["+strings.Join(codes, ";")+"m", s)
}

// fitRow truncates or pads s to exactly w cells.
func diffFit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = render.Truncate(s, w)
	if n := render.Width(s); n < w {
		s += strings.Repeat(" ", w-n)
	}
	return s
}

// Render draws the screen as exactly h rows of w cells.
func (v *DiffViewer) Render(env dialogs.Env, w, h int) []string {
	if w <= 0 || h <= 0 {
		return nil
	}
	v.setProfile(env)
	v.setWidth(w)
	out := make([]string, 0, h)
	head, foot := 1, 1
	if v.full || h < 4 {
		head, foot = 0, 0
	}
	bodyH := h - head - foot
	v.vh, v.bodyY = bodyH, head
	if head > 0 {
		out = append(out, v.header(w))
	}
	// the tree and the rows must be built for the width of this Render
	tw := 0
	if !v.full && !v.hideTree && w >= 50 {
		tw = v.treeWidth(w)
	}
	v.tw = tw
	v.clampTop()
	dw := w - tw
	if tw > 0 {
		dw--
	}
	left := v.treeRows(tw, bodyH)
	right := v.diffRows(env, dw, bodyH)
	for i := 0; i < bodyH; i++ {
		row := right[i]
		if tw > 0 {
			row = left[i] + v.paint("text-weak", false, "│") + row
		}
		out = append(out, row)
	}
	if foot > 0 {
		out = append(out, v.footer(env, w))
	}
	v.overlayMenu(out, w)
	return out
}

func (v *DiffViewer) header(w int) string {
	m, n := v.Marked()
	layout := "unified"
	if v.Split(w) {
		layout = "split"
	}
	scope := "selected file"
	if v.all {
		scope = "all files"
	}
	left := " " + v.paint("primary", true, "Diff") + "  " + v.paint("text-strong", true, v.source.Label()) +
		v.paint("text-weak", false, "  "+layout+" · "+scope)
	if p := v.Selected(); p != "" {
		left += "  " + v.paint("text-base", false, p)
	}
	if v.loading {
		left += v.paint("text-weak", false, "  loading…")
	}
	right := v.paint("success", true, fmt.Sprintf("%d/%d", m, n)) + v.paint("text-weak", false, " reviewed ")
	gap := w - render.Width(left) - render.Width(right)
	if gap < 1 {
		return render.Truncate(left, w)
	}
	return left + strings.Repeat(" ", gap) + right
}

func (v *DiffViewer) footer(env dialogs.Env, w int) string {
	var parts []string
	if pend, next := v.SeqPending(env); len(pend) > 0 {
		// The pending Key_Sequence and the keys that continue it (Requirement 22.57).
		chords := make([]string, len(pend))
		for i, c := range pend {
			chords[i] = c.String()
		}
		for _, c := range next {
			parts = append(parts, c.Key+" "+c.Title)
		}
		return " " + v.paint("primary", false, strings.Join(chords, " ")+" …") + "  " +
			v.paint("text-weak", false, diffFit(strings.Join(parts, "  "), max(w-len(chords)*4-6, 0)))
	}
	for _, a := range []struct {
		a     keys.Action
		label string
	}{
		{keys.ActDiffHunkNext, "hunk"}, {keys.ActDiffFileNext, "file"}, {keys.ActDiffMark, "mark"},
		{keys.ActDiffToggleView, "view"}, {keys.ActDiffToggleTree, "tree"}, {keys.ActDiffSingle, "all"},
		{keys.ActDiffSource, "source"}, {keys.ActDiffFullscreen, "full"}, {keys.ActDiffHelp, "help"},
		{keys.ActDiffClose, "close"},
	} {
		if k := env.Keys.Display(a.a); k != "" {
			parts = append(parts, k+" "+a.label)
		}
	}
	return " " + v.paint("text-weak", false, diffFit(strings.Join(parts, "  "), w-1))
}

func (v *DiffViewer) treeRows(tw, h int) []string {
	rows := make([]string, h)
	if tw <= 0 {
		return rows
	}
	selRow := 0
	for i, r := range v.tree {
		if r.File == v.sel && r.File >= 0 {
			selRow = i
		}
	}
	if selRow < v.treeTop {
		v.treeTop = selRow
	}
	if selRow >= v.treeTop+h {
		v.treeTop = selRow - h + 1
	}
	v.treeTop = max(min(v.treeTop, len(v.tree)-h), 0)
	for i := range rows {
		ri := v.treeTop + i
		if ri >= len(v.tree) {
			rows[i] = strings.Repeat(" ", tw)
			continue
		}
		rows[i] = v.treeRow(v.tree[ri], tw)
	}
	return rows
}

func (v *DiffViewer) treeRow(r TreeRow, tw int) string {
	indent := strings.Repeat("  ", r.Depth)
	if r.Dir {
		return " " + v.paint("text-strong", false, diffFit(indent+r.Name+"/", tw-1))
	}
	f := v.files[r.File]
	selected := r.File == v.sel
	marker := " "
	if selected {
		marker = v.paint("primary", true, "›")
	}
	marked := v.isMarked(f)
	add, del := fileCounts(f)
	counts := add
	if del != "" {
		counts += " " + del
	}
	cw := render.Width(counts)
	avail := tw - 1 - render.Width(indent) - 2 - cw - 1
	name := diffFit(r.Name, max(avail, 1))
	mark := "  "
	nameStyled := v.paint("text-base", selected, name)
	if marked {
		mark = v.paint("success", true, "✓") + " "
		nameStyled = v.paint("text-weak", selected, name)
	}
	countsStyled := v.paint("diffAdd", false, add)
	if del != "" {
		countsStyled += " " + v.paint("diffDelete", false, del)
	}
	row := marker + indent + mark + nameStyled + " " + countsStyled
	return diffFit(row, tw)
}

func (v *DiffViewer) diffRows(_ dialogs.Env, dw, h int) []string {
	out := make([]string, h)
	blank := strings.Repeat(" ", max(dw, 0))
	for i := range out {
		out[i] = blank
	}
	if dw <= 0 {
		return out
	}
	var msg string
	switch {
	case v.err != "":
		msg = "Could not load the changed files: " + v.err + ". Press r to retry."
	case v.loading && len(v.files) == 0:
		msg = DiffLoadingText
	case v.noTurn:
		msg = DiffNoTurnText
	case len(v.files) == 0:
		msg = DiffNoFilesText
	}
	if msg != "" {
		for i, l := range render.Wrap(msg, dw-2) {
			if i >= h {
				break
			}
			tok := theme.Token("text-weak")
			if v.err != "" {
				tok = "error"
			}
			out[i] = " " + v.paint(tok, false, diffFit(l, dw-1))
		}
		return out
	}
	rows := v.content().rows
	for i := 0; i < h && v.top+i < len(rows); i++ {
		out[i] = diffFit(rows[v.top+i], dw)
	}
	return out
}

// ---- help dialog ----

type diffHelp struct {
	lines []string
	top   int
}

// DiffHelpLines lists every Diff_Viewer action with its current keys.
func DiffHelpLines(r keys.Resolved) []string {
	out := make([]string, 0, len(diffActions))
	for _, d := range diffActions {
		ks := r.Keys(d.a)
		k := strings.Join(ks, " / ")
		if k == "" {
			k = "(unbound)"
		}
		out = append(out, fmt.Sprintf("%-16s %s", k, d.label))
	}
	return out
}

func (h *diffHelp) Key(k dialogs.Key) dialogs.Result {
	switch {
	case k.Cancel(), k.Is("q"), k.Is("enter"):
		return dialogs.Result{Done: true}
	case k.Is("up"):
		h.top = max(h.top-1, 0)
	case k.Is("down"):
		h.top++
	}
	return dialogs.Result{}
}

func (h *diffHelp) Mouse(m dialogs.Mouse) dialogs.Result {
	h.top = max(h.top+m.Wheel, 0)
	return dialogs.Result{}
}

func (h *diffHelp) Render(w, rows int) []string {
	room := max(rows-2, 1)
	h.top = min(h.top, max(len(h.lines)-room, 0))
	out := []string{diffFit("Diff viewer keys", w)}
	for i := 0; i < room && h.top+i < len(h.lines); i++ {
		out = append(out, diffFit(h.lines[h.top+i], w))
	}
	for len(out) < rows-1 {
		out = append(out, strings.Repeat(" ", w))
	}
	if rows > 1 {
		out = append(out, diffFit("esc or q close", w))
	}
	return out[:min(len(out), rows)]
}

func init() {
	Register(KindDiffHelp, func(env dialogs.Env, _ store.DialogState) *dialogs.Entry {
		return &dialogs.Entry{Dialog: &diffHelp{lines: DiffHelpLines(env.Keys)}}
	})
}
