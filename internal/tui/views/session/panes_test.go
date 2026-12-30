package session

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
)

// The pane rectangles repeat Render's row arithmetic, so a click on a row that
// Render drew as the Composer or the Timeline must focus that pane
// (Requirement 21.92).
func TestPanesMatchWhatRenderDraws(t *testing.T) {
	for _, size := range [][2]int{{120, 40}, {80, 24}} {
		r := newRig(t, size[0], size[1], textMsg("m1", "s1", "user", 1, "hello there"), textMsg("m2", "s1", "assistant", 2, "general kenobi"))
		rows := strings.Split(r.screen(), "\n")
		find := func(sub string) int {
			for i, l := range rows {
				if strings.Contains(l, sub) {
					return i
				}
			}
			t.Fatalf("%v: no row with %q:\n%s", size, sub, r.screen())
			return -1
		}
		col := func(row int, sub string) int { return strings.Index(rows[row], sub) }
		compRow, tlRow := find("Send a follow-up"), find("hello there")
		click := func(x, y int) app.Pane {
			r.h.Send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
			return r.h.Model().Focus()
		}
		if got := click(col(tlRow, "hello"), tlRow); got != app.PaneTimeline {
			t.Errorf("%v: a click on the Timeline focuses %s", size, got)
		}
		if got := click(col(compRow, "Send"), compRow); got != app.PaneComposer {
			t.Errorf("%v: a click on the Composer focuses %s", size, got)
		}
		if size[0] >= SidebarMinCols {
			r.h.Send(app.RunAction{Action: keys.ActSidebar})
			rows = strings.Split(r.screen(), "\n")
			tlRow, compRow = find("hello there"), find("Send a follow-up")
			if got := click(1, tlRow); got != app.PaneSidebar {
				t.Errorf("%v: a click on the sidebar focuses %s", size, got)
			}
			if got := click(col(tlRow, "hello"), tlRow); got != app.PaneTimeline {
				t.Errorf("%v: with the sidebar, a click on the Timeline focuses %s", size, got)
			}
			if got := click(col(compRow, "Send"), compRow); got != app.PaneComposer {
				t.Errorf("%v: with the sidebar, a click on the Composer focuses %s", size, got)
			}
		}
	}
}
