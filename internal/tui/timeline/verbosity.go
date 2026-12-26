package timeline

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// Verbosity levels besides VerbosityLow (Requirement 22.6).
const (
	VerbosityMedium = prefs.VerbosityMedium
	VerbosityHigh   = prefs.VerbosityHigh
)

// NormalizeVerbosity returns level when it is low, medium or high (in any
// case) and medium otherwise.
func NormalizeVerbosity(level string) string {
	switch l := strings.ToLower(strings.TrimSpace(level)); l {
	case VerbosityLow, VerbosityMedium, VerbosityHigh:
		return l
	}
	return VerbosityMedium
}

// NextVerbosity is the level the cycle action moves to: low, medium, high and
// back to low. Three steps return the starting level.
func NextVerbosity(level string) string {
	switch NormalizeVerbosity(level) {
	case VerbosityLow:
		return VerbosityMedium
	case VerbosityMedium:
		return VerbosityHigh
	}
	return VerbosityLow
}

// VerbosityTitle is the palette title of the cycle action: `Verbosity: Low`.
func VerbosityTitle(level string) string {
	l := NormalizeVerbosity(level)
	return "Verbosity: " + strings.ToUpper(l[:1]) + l[1:]
}

// ApplyVerbosity returns the rows to show at a level. It is pure.
//
//   - medium returns rows unchanged.
//   - high returns the same rows; the groups are expanded by ExpandForVerbosity
//     because expansion is part of the view's expand state, not of the rows.
//   - low wraps each run of tool, reasoning and instruction-load rows of one
//     turn into an Activity_Summary row. BuildRows already does that when
//     RowOpts.Verbosity is low; the rows are then returned as they are.
//
// ctx gives the messages and options BuildRows ran with.
func ApplyVerbosity(rows []Row, level string, ctx RowCtx) []Row {
	if NormalizeVerbosity(level) != VerbosityLow || ctx.Opts.Verbosity == VerbosityLow {
		return rows
	}
	return foldActivity(rows, ctx.Messages, ctx.Opts)
}

// ExpandForVerbosity returns the expand state a level implies when it is
// entered. high expands every group of exploration tools, every reasoning row
// and every tool row; the other levels return to the collapsed defaults for
// those kinds. Per-row choices of those kinds are dropped. The input is not
// modified.
func ExpandForVerbosity(st store.ExpandState, level string, rows []Row) store.ExpandState {
	next := cloneExpand(st)
	on := NormalizeVerbosity(level) == VerbosityHigh
	next.Tools, next.Reasoning = on, on
	for _, r := range rows {
		switch r.Kind {
		case RowReasoning, RowTool, RowToolGroup, RowActivity:
			delete(next.Rows, r.ID)
		}
	}
	return next
}

func init() {
	// The fold runs before the passes of other tasks (priority 0), so a
	// Turn_Footer or notice row they add never breaks a run.
	RegisterPostRowsPriority(-100, func(rows []Row, ctx RowCtx) []Row {
		if ctx.State == nil {
			return rows
		}
		return ApplyVerbosity(rows, ctx.State.Prefs.String(prefs.KeyVerbosity), ctx)
	})
}
