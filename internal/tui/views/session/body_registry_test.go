package session

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
)

// withBodyHooks resets the registries for one test and restores them after.
func withBodyHooks(t *testing.T) {
	t.Helper()
	bodyReg.mu.Lock()
	b, r, f := bodyReg.body, bodyReg.rows, bodyReg.footers
	bodyReg.body, bodyReg.rows, bodyReg.footers = nil, nil, nil
	bodyReg.mu.Unlock()
	widthFn.mu.Lock()
	wf := widthFn.fn
	widthFn.fn = nil
	widthFn.mu.Unlock()
	edgeFn.mu.Lock()
	ef := edgeFn.fn
	edgeFn.fn = nil
	edgeFn.mu.Unlock()
	t.Cleanup(func() {
		bodyReg.mu.Lock()
		bodyReg.body, bodyReg.rows, bodyReg.footers = b, r, f
		bodyReg.mu.Unlock()
		widthFn.mu.Lock()
		widthFn.fn = wf
		widthFn.mu.Unlock()
		edgeFn.mu.Lock()
		edgeFn.fn = ef
		edgeFn.mu.Unlock()
	})
}

func TestSidebarWidthDefaultAndRegistered(t *testing.T) {
	withBodyHooks(t)
	if got := SidebarWidth(app.Env{}, 130); got != 42 {
		t.Fatalf("default = %d", got)
	}
	RegisterSidebarWidth(func(_ app.Env, total int) int { return 40 })
	if got := SidebarWidth(app.Env{}, 120); got != 40 {
		t.Fatalf("registered = %d", got)
	}
	if got := SidebarWidth(app.Env{}, 20); got != 18 {
		t.Fatalf("limited to total-2: %d", got)
	}
	defer func() {
		if recover() == nil {
			t.Fatal("a second registration must panic")
		}
	}()
	RegisterSidebarWidth(func(app.Env, int) int { return 1 })
}

func TestSidebarWidthChangesRenderAndPanes(t *testing.T) {
	withBodyHooks(t)
	RegisterSidebarWidth(func(app.Env, int) int { return 40 })
	RegisterSidebarEdge(func(app.Env) string { return "┃" })
	r := newRig(t, 120, 30)
	r.h.Send(app.RunAction{Action: keys.ActSidebar})
	rows := strings.Split(r.screen(), "\n")
	found := false
	for _, l := range rows {
		if i := strings.Index(l, "┃"); i == 40 {
			found = true
		}
	}
	if !found {
		t.Fatalf("no edge at column 40:\n%s", r.screen())
	}
	for _, p := range r.v.Panes(app.Env{State: r.h.Model().State()}, 120, 30) {
		if p.Pane == app.PaneSidebar && p.Rect.W != 40 {
			t.Fatalf("sidebar pane width %d", p.Rect.W)
		}
	}
}

func TestSidebarFooterStaysPinned(t *testing.T) {
	withBodyHooks(t)
	RegisterSidebarFooter(func(_ *View, _ app.Env, _ string, w, h int) []string { return []string{"dir", "ver"} })
	r := newRig(t, 120, 30)
	r.h.Send(app.RunAction{Action: keys.ActSidebar})
	env := app.Env{State: r.h.Model().State()}
	for _, h := range []int{30, 10} {
		lines := r.v.renderSidebar(env, "s1", 32, h)
		if len(lines) != h || lines[h-2] != "dir" || lines[h-1] != "ver" {
			t.Fatalf("h=%d: %q", h, lines)
		}
	}
	// Sections above the footer scroll; the footer does not.
	r.v.sbScroll = 3
	lines := r.v.renderSidebar(env, "s1", 32, 10)
	if lines[8] != "dir" || lines[9] != "ver" {
		t.Fatalf("scrolled: %q", lines)
	}
}

func TestSidebarWithoutHooksIsUnchanged(t *testing.T) {
	withBodyHooks(t)
	r := newRig(t, 120, 30)
	r.h.Send(app.RunAction{Action: keys.ActSidebar})
	env := app.Env{State: r.h.Model().State()}
	if got := len(r.v.renderSidebar(env, "s1", 32, 30)); got > 30 {
		t.Fatalf("lines %d", got)
	}
	if !strings.Contains(r.screen(), "│") {
		t.Fatal("default edge")
	}
}

func TestBodyDecoratorAndComposerRows(t *testing.T) {
	withBodyHooks(t)
	RegisterBodyDecorator(func(_ *View, _ app.Env, _ string, w, h int) *BodyColumns {
		return &BodyColumns{Right: 2, Paint: func(rows int) []string {
			out := make([]string, rows)
			for i := range out {
				out[i] = " #"
			}
			return out
		}}
	})
	RegisterComposerRows(func(_ *View, _ app.Env, _ string, w int) []string { return []string{"JOBROW"} })
	r := newRig(t, 80, 24)
	rows := strings.Split(r.screen(), "\n")
	hasBar, jobRow, compRow := 0, -1, -1
	for i, l := range rows {
		if strings.HasSuffix(strings.TrimRight(l, " "), " #") {
			hasBar++
		}
		if strings.Contains(l, "JOBROW") {
			jobRow = i
		}
		if strings.Contains(l, "Send a follow-up") || strings.Contains(l, "Ask anything") {
			compRow = i
		}
	}
	if hasBar == 0 {
		t.Fatalf("no reserved column:\n%s", r.screen())
	}
	if jobRow < 0 || compRow != jobRow+1 {
		t.Fatalf("composer row above the composer: job %d composer %d\n%s", jobRow, compRow, r.screen())
	}
	// Panes counts the same rows: a click on the composer still focuses it.
	r.h.Send(tea.MouseClickMsg{X: strings.Index(rows[compRow], "▎"), Y: compRow, Button: tea.MouseLeft})
	if r.h.Model().Focus() != app.PaneComposer {
		t.Fatalf("focus %s", r.h.Model().Focus())
	}
	for _, p := range r.v.Panes(app.Env{State: r.h.Model().State()}, 80, 24) {
		if p.Pane == app.PaneTimeline && p.Rect.W != 74 {
			t.Fatalf("timeline pane width %d", p.Rect.W)
		}
	}
}
