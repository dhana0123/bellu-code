package app

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// A click on the × of a tab closes that tab and keeps the active one.
func TestTabCloseButtonClosesThatTab(t *testing.T) {
	s := newTabsShell(t, "top", false)
	s.openSessions("a", "b", "c")
	screen(s.Headless, 100, 30)
	_, spans := TabStripSpans(s.Model().Tabs(), s.State(), 100)
	if len(spans) != 3 {
		t.Fatalf("spans %+v", spans)
	}
	s.Send(tea.MouseClickMsg{X: spans[0].Close, Y: 0, Button: tea.MouseLeft})
	got := s.Model().Tabs()
	if len(got.Items) != 2 || got.ActiveID() != "c" {
		t.Fatalf("tabs after closing a: %+v", got)
	}
	_, spans = TabStripSpans(got, s.State(), 100)
	s.Send(tea.MouseClickMsg{X: spans[1].Close, Y: 0, Button: tea.MouseLeft})
	if got := s.Model().Tabs(); len(got.Items) != 1 || got.ActiveID() != "b" {
		t.Fatalf("tabs after closing the active c: %+v", got)
	}
}
