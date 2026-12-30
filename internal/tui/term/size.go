package term

import "fmt"

// Minimum supported terminal size.
const (
	MinCols = 60
	MinRows = 16
)

// SizeOK reports whether the terminal is at least MinCols by MinRows.
func SizeOK(cols, rows int) bool { return cols >= MinCols && rows >= MinRows }

// SizeWarning is the text shown instead of the views while the terminal is too small.
func SizeWarning(cols, rows int) string {
	return fmt.Sprintf("Terminal too small: %dx%d. Minimum size is %dx%d.", cols, rows, MinCols, MinRows)
}

// Gate shows the warning while the terminal is too small. It holds no view state:
// the caller keeps its model untouched and renders View only when Show is false.
type Gate struct{ Cols, Rows int }

// Show reports whether the warning replaces the normal view.
func (g Gate) Show() bool { return !SizeOK(g.Cols, g.Rows) }

// Warning returns the warning text for the current size.
func (g Gate) Warning() string { return SizeWarning(g.Cols, g.Rows) }

// Render returns the warning when the gate is closed and normal() otherwise.
// normal is not called while the warning shows, so the underlying state is not touched.
func (g Gate) Render(normal func() string) string {
	if g.Show() {
		return g.Warning()
	}
	return normal()
}
