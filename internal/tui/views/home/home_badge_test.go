package home_test

import (
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// A session with pending permission or question requests shows its count on
// its row of the recent list (Requirement 21.16) and loses it with the last
// answer (Requirement 21.161).
func TestRecentListShowsThePendingBadge(t *testing.T) {
	f := &fakeAPI{sessions: []wire.SessionInfo{session(0, "first task", time.Minute), session(1, "second task", 2*time.Minute)}}
	h, _ := rig(t, f, 80, 30)
	row := func(title string) string {
		for _, l := range screen(h, 80, 30) {
			if strings.Contains(l, title) {
				return plain([]string{l})
			}
		}
		t.Fatalf("no row for %q", title)
		return ""
	}
	if strings.Contains(row("first task"), "pending") {
		t.Fatalf("badge without a request: %q", row("first task"))
	}
	h.SendAll(
		store.PermissionRequested{Data: wire.PermissionRequest{ID: "p1", SessionID: "s00"}},
		store.QuestionAsked{Data: wire.QuestionRequest{ID: "q1", SessionID: "s00"}},
	)
	if r := row("first task"); !strings.Contains(r, "[2 pending]") || !strings.Contains(r, "1m ago") {
		t.Fatalf("row %q", r)
	}
	if strings.Contains(row("second task"), "pending") {
		t.Fatal("badge on another session")
	}
	h.Send(store.PermissionReplied{Data: wire.PermissionRepliedData{ID: "p1", SessionID: "s00"}})
	if r := row("first task"); !strings.Contains(r, "[1 pending]") {
		t.Fatalf("row after one answer %q", r)
	}
	h.Send(store.QuestionReplied{Data: wire.QuestionRepliedData{ID: "q1", SessionID: "s00"}})
	if strings.Contains(row("first task"), "pending") {
		t.Fatal("badge stays after the last answer")
	}
}
