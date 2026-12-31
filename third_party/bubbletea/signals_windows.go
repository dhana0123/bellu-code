//go:build windows

package tea

import (
	"time"

	"github.com/charmbracelet/x/term"
)

// resizePoll is how often the visible console window size is checked.
const resizePoll = 250 * time.Millisecond

// listenForResize watches the visible size of the console window.
//
// Bellu Code patch (BELLU_PATCH.md): Windows has no SIGWINCH, and the console
// reports only changes of its screen buffer, which can be wider and taller
// than the visible window (cmd.exe then shows scroll bars). Drawing for the
// buffer size makes the console scroll sideways and the screen looks broken,
// so the window size is polled and sent when it changes.
func (p *Program) listenForResize(done chan struct{}) {
	defer close(done)
	t := time.NewTicker(resizePoll)
	defer t.Stop()
	lastW, lastH := -1, -1
	for {
		select {
		case <-p.ctx.Done():
			return
		case <-t.C:
		}
		w, h, err := term.GetSize(p.ttyOutput.Fd())
		if err != nil {
			continue
		}
		if lastW < 0 {
			lastW, lastH = w, h // the start size is sent by Run
			continue
		}
		if w != lastW || h != lastH {
			lastW, lastH = w, h
			p.checkResize()
		}
	}
}

// visibleWindowSize replaces the size of a console resize event, which is the
// screen buffer size, with the size of the visible window.
func (p *Program) visibleWindowSize(w, h int) (int, int) {
	if p.ttyOutput == nil {
		return w, h
	}
	if vw, vh, err := term.GetSize(p.ttyOutput.Fd()); err == nil && vw > 0 && vh > 0 {
		return drawWidth(vw), vh
	}
	return drawWidth(w), h
}

// drawWidth leaves the last console column empty. Windows consoles move the
// cursor to the next line as soon as a character is written in the last
// column, while the renderer expects it to stay there until the next
// character; its next cursor move then lands on the wrong row and column and
// whole lines are drawn shifted to the left edge.
func drawWidth(w int) int {
	if w > 1 {
		return w - 1
	}
	return w
}
