package timeline

import (
	"sort"
	"sync"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
)

// RowCtx is what a post-row pass sees besides the rows.
type RowCtx struct {
	// SessionID is the session the rows belong to, "" when it is not known.
	SessionID string
	// Messages are the messages the base rows were built from, in order.
	Messages []*store.MessageState
	// Opts are the options BuildRows ran with.
	Opts RowOpts
	// State is the UI state, nil when the caller gave none (tests).
	State *store.State
}

// PostRowsFunc is a pass that runs after the base rows are built. It may add,
// replace or remove rows and returns the rows to show. It must not change the
// rows it receives in place (copy first) and must be pure: the same input gives
// the same rows. A row that a pass adds needs a stable ID, and a Version that
// changes whenever its content changes, because both key the render cache.
type PostRowsFunc func(rows []Row, ctx RowCtx) []Row

type postRows struct {
	priority int
	seq      int
	fn       PostRowsFunc
}

var post = struct {
	mu   sync.RWMutex
	list []postRows // sorted by priority, then registration order
	seq  int
}{}

// RegisterPostRows adds a pass with priority 0. See RegisterPostRowsPriority.
func RegisterPostRows(fn PostRowsFunc) { RegisterPostRowsPriority(0, fn) }

// RegisterPostRowsPriority adds a pass. BuildRows runs the passes in order of
// priority (lower first), then registration order, on the rows after grouping
// and the built-in verbosity fold. A pass that panics is skipped and its input
// rows stay. It panics on a nil function. Call it from an init function.
func RegisterPostRowsPriority(priority int, fn PostRowsFunc) {
	if fn == nil {
		panic("timeline: RegisterPostRows: nil function")
	}
	post.mu.Lock()
	defer post.mu.Unlock()
	post.seq++
	post.list = append(post.list, postRows{priority, post.seq, fn})
	sort.SliceStable(post.list, func(i, j int) bool {
		a, b := post.list[i], post.list[j]
		if a.priority != b.priority {
			return a.priority < b.priority
		}
		return a.seq < b.seq
	})
}

// applyPostRows runs the registered passes. With none registered it returns rows.
func applyPostRows(rows []Row, ctx RowCtx) []Row {
	post.mu.RLock()
	list := post.list
	post.mu.RUnlock()
	for _, p := range list {
		rows = runPass(p.fn, rows, ctx)
	}
	return rows
}

func runPass(fn PostRowsFunc, rows []Row, ctx RowCtx) (out []Row) {
	defer func() {
		if recover() != nil {
			out = rows
		}
	}()
	return fn(rows, ctx)
}

// ---- rows of a kind that BuildRows does not make ----

// RowRenderCtx is what a row renderer or a line decorator receives.
type RowRenderCtx struct {
	Width   int
	Profile theme.Profile
	Flags   ExpandFlags
	// Expanded reports Flags&FlagExpanded.
	Expanded bool
}

// RowRenderer draws the rows of one kind that a post-row pass adds. It returns
// lines no wider than ctx.Width.
type RowRenderer func(row Row, ctx RowRenderCtx) []string

var builtinKinds = map[RowKind]bool{
	RowUser: true, RowAssistantText: true, RowReasoning: true, RowTool: true,
	RowToolGroup: true, RowDiff: true, RowError: true, RowStatus: true,
	RowEmpty: true, RowGeneric: true, RowActivity: true,
}

var rowRenderers = struct {
	mu sync.RWMutex
	m  map[RowKind]RowRenderer
	ld []LineDecorator
}{m: map[RowKind]RowRenderer{}}

// RegisterRowRenderer sets the renderer of a row kind that a post-row pass adds.
// It panics on an empty or built-in kind, a nil function or a kind that already
// has a renderer. Call it from an init function.
func RegisterRowRenderer(kind RowKind, fn RowRenderer) {
	if kind == "" || builtinKinds[kind] || fn == nil {
		panic("timeline: RegisterRowRenderer: needs a new kind and a function")
	}
	rowRenderers.mu.Lock()
	defer rowRenderers.mu.Unlock()
	if _, dup := rowRenderers.m[kind]; dup {
		panic("timeline: RegisterRowRenderer: duplicate kind " + string(kind))
	}
	rowRenderers.m[kind] = fn
}

// RenderRegistered draws row with the renderer registered for its kind. It
// reports false when the kind has none.
func RenderRegistered(row Row, ctx RowRenderCtx) ([]string, bool) {
	rowRenderers.mu.RLock()
	fn, ok := rowRenderers.m[row.Kind]
	rowRenderers.mu.RUnlock()
	if !ok {
		return nil, false
	}
	return fn(row, ctx), true
}

// LineDecorator changes the lines of any rendered row, for example to underline
// links or to fade a footer in. It receives the lines of the row and returns
// the lines to show; it may change their count. It must keep every line
// no wider than ctx.Width.
type LineDecorator func(row Row, ctx RowRenderCtx, lines []string) []string

// RegisterLineDecorator adds a decorator. The decorators run in registration
// order after the row was drawn. It panics on a nil function. Call it from an
// init function.
func RegisterLineDecorator(fn LineDecorator) {
	if fn == nil {
		panic("timeline: RegisterLineDecorator: nil function")
	}
	rowRenderers.mu.Lock()
	defer rowRenderers.mu.Unlock()
	rowRenderers.ld = append(rowRenderers.ld, fn)
}

// DecorateLines runs the registered line decorators. With none registered it
// returns lines. A decorator that panics is skipped.
func DecorateLines(row Row, ctx RowRenderCtx, lines []string) []string {
	rowRenderers.mu.RLock()
	list := rowRenderers.ld
	rowRenderers.mu.RUnlock()
	for _, fn := range list {
		lines = decorate(fn, row, ctx, lines)
	}
	return lines
}

func decorate(fn LineDecorator, row Row, ctx RowRenderCtx, lines []string) (out []string) {
	defer func() {
		if recover() != nil {
			out = lines
		}
	}()
	return fn(row, ctx, lines)
}
