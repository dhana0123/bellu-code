//go:build !windows

package tea

// visibleWindowSize returns the size of a resize event as is; only Windows
// reports a screen buffer size that can differ from the window size.
func (p *Program) visibleWindowSize(w, h int) (int, int) { return w, h }
