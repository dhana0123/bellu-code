package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func TestPendingBadgeText(t *testing.T) {
	if PendingTabBadge(0) != "" || PendingRowBadge(-1) != "" {
		t.Fatal("badge without a request")
	}
	if PendingTabBadge(3) != "(3)" || PendingRowBadge(2) != "[2 pending]" {
		t.Fatalf("%q %q", PendingTabBadge(3), PendingRowBadge(2))
	}
}

func TestTabsShowThePendingBadgeInTheWarningToken(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	s := newTabsShell(t, "top", false)
	s.openSessions("a", "b")
	s.SendAll(
		store.PermissionRequested{Data: wire.PermissionRequest{ID: "p1", SessionID: "b"}},
		store.QuestionAsked{Data: wire.QuestionRequest{ID: "q1", SessionID: "b"}},
	)
	row := strings.Split(screen(s.Headless, 100, 30), "\n")[0]
	if !strings.Contains(row, "2 b") || !strings.Contains(row, "(2)") || strings.Contains(strings.SplitN(row, "2 b", 2)[0], "(") {
		t.Fatalf("tab strip %q", row)
	}
	// The frame text holds the badge in the warning color.
	raw := TabStrip(s.Model().Tabs(), s.State(), 100)
	warn := Paint("warning", "(2)")
	if warn == "(2)" || !strings.Contains(raw, warn) {
		t.Fatalf("badge is not painted in the warning token: %q", raw)
	}
	s.Send(store.PermissionReplied{Data: wire.PermissionRepliedData{ID: "p1", SessionID: "b"}})
	if !strings.Contains(TabStrip(s.Model().Tabs(), s.State(), 100), "(1)") {
		t.Fatal("badge did not drop to 1")
	}
	s.Send(store.QuestionReplied{Data: wire.QuestionRepliedData{ID: "q1", SessionID: "b"}})
	if strings.Contains(TabStrip(s.Model().Tabs(), s.State(), 100), "(") {
		t.Fatal("badge stays after the last answer")
	}
}

func TestWindowAttentionTitlePrefix(t *testing.T) {
	s := newShell(t, Options{Init: func(st *store.State) {
		st.Sessions["a"] = &store.SessionState{Meta: wire.SessionInfo{ID: "a", Title: "Fix"}}
	}})
	s.openSessions("a")
	s.Send(tea.BlurMsg{})
	s.Send(store.PermissionRequested{Data: wire.PermissionRequest{ID: "p1", SessionID: "a"}})
	if got := s.Model().Title(); got != "(!) Bellu Code | Fix" {
		t.Fatalf("title while unfocused with a request: %q", got)
	}
	s.Send(tea.FocusMsg{})
	if got := s.Model().Title(); got != "Bellu Code | Fix" {
		t.Fatalf("title after focus: %q", got)
	}
	s.Send(tea.BlurMsg{})
	if got := s.Model().Title(); !strings.HasPrefix(got, "(!) ") {
		t.Fatalf("title after blur: %q", got)
	}
	s.Send(store.PermissionReplied{Data: wire.PermissionRepliedData{ID: "p1", SessionID: "a"}})
	if got := s.Model().Title(); got != "Bellu Code | Fix" {
		t.Fatalf("title after the answer: %q", got)
	}
}
