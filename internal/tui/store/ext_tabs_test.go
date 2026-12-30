package store_test

import (
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func tid(i int) string { return string(rune('a' + i)) }

func TestUnreadMarksFromIdleAndError(t *testing.T) {
	s := store.NewState()
	s.Route = store.Route{Kind: store.RouteSession, SessionID: "a"}
	s, _ = store.Reduce(s, store.SessionIdle{Data: wire.SessionIdleData{SessionID: "a"}})
	if s.TabNav.Kind("a") != store.UnreadNone {
		t.Fatal("the shown tab must not get a mark")
	}
	s, _ = store.Reduce(s, store.SessionIdle{Data: wire.SessionIdleData{SessionID: "b"}})
	s, _ = store.Reduce(s, store.SessionError{Data: wire.SessionErrorData{SessionID: "c"}})
	if s.TabNav.Kind("b") != store.UnreadActivity || s.TabNav.Kind("c") != store.UnreadError {
		t.Fatalf("marks %v", s.TabNav.Unread)
	}
	// An error mark stays when the session then goes idle.
	s, _ = store.Reduce(s, store.SessionIdle{Data: wire.SessionIdleData{SessionID: "c"}})
	if s.TabNav.Kind("c") != store.UnreadError {
		t.Fatal("idle replaced an error mark")
	}
	old := s.TabNav
	s2 := s
	s2.TabNav = s.TabNav.Clear("b")
	if old.Kind("b") != store.UnreadActivity || s2.TabNav.Kind("b") != store.UnreadNone {
		t.Fatal("Clear changed its receiver")
	}
}

func TestRecordCapsAndDedups(t *testing.T) {
	var n store.TabNav
	for i := 0; i < 80; i++ {
		n = n.Record(tid(i % 7)).Record(tid(i % 7))
	}
	if len(n.History) != store.MaxTabHistory {
		t.Fatalf("history %d", len(n.History))
	}
	for i := 1; i < len(n.History); i++ {
		if n.History[i] == n.History[i-1] {
			t.Fatalf("equal neighbours at %d", i)
		}
	}
}

// Feature: bellu-code-tui, Property 62: Unread navigation and Tab_History stay valid
// **Validates: Requirements 21.6, 21.8, 21.9, 21.10**
func TestPropertyUnreadNavigation(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		count := rapid.IntRange(0, 12).Draw(rt, "tabs")
		var tabs []string
		var n store.TabNav
		marked := 0
		for i := 0; i < count; i++ {
			tabs = append(tabs, tid(i))
			if rapid.Bool().Draw(rt, "mark") {
				n = n.Mark(tid(i), rapid.SampledFrom([]store.UnreadKind{store.UnreadActivity, store.UnreadError}).Draw(rt, "kind"))
				marked++
			}
		}
		active := rapid.IntRange(-1, max(count-1, -1)).Draw(rt, "active")
		dir := rapid.SampledFrom([]int{-1, 1}).Draw(rt, "dir")
		id, ok := store.NextUnread(n, tabs, active, dir)
		if ok != (marked > 0) {
			rt.Fatalf("ok=%v with %d marks", ok, marked)
		}
		if ok && n.Kind(id) == store.UnreadNone {
			rt.Fatalf("picked unmarked %q", id)
		}
		if !ok {
			if id != "" {
				rt.Fatalf("no mark but id %q", id)
			}
			return // the caller keeps the active tab
		}
		if active < 0 {
			return
		}
		// Reference: the nearest marked tab in the direction, wrapping.
		want := ""
		for i := 1; i <= count; i++ {
			c := tabs[((active+dir*i)%count+count)%count]
			if n.Kind(c) != store.UnreadNone {
				want = c
				break
			}
		}
		if id != want {
			rt.Fatalf("active %d dir %d: got %q, want %q", active, dir, id, want)
		}
	})
}

func TestNextUnreadWraps(t *testing.T) {
	tabs := []string{"a", "b", "c", "d"}
	n := store.TabNav{}.Mark("a", store.UnreadActivity).Mark("c", store.UnreadError)
	for _, c := range []struct {
		active, dir int
		want        string
	}{{3, 1, "a"}, {0, 1, "c"}, {2, 1, "a"}, {0, -1, "c"}, {2, -1, "a"}, {1, -1, "a"}} {
		if got, _ := store.NextUnread(n, tabs, c.active, c.dir); got != c.want {
			t.Errorf("active %d dir %d = %q, want %q", c.active, c.dir, got, c.want)
		}
	}
	if _, ok := store.NextUnread(store.TabNav{}, tabs, 1, 1); ok {
		t.Fatal("no marks must report false")
	}
}

// Feature: bellu-code-tui, Property 62: Unread navigation and Tab_History stay valid
// **Validates: Requirements 21.9, 21.10**
func TestPropertyTabHistory(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		var n store.TabNav
		open := map[string]bool{}
		for i := 0; i < 8; i++ {
			open[tid(i)] = true
		}
		isOpen := func(id string) bool { return open[id] }
		cur := ""
		steps := rapid.IntRange(0, 200).Draw(rt, "steps")
		for i := 0; i < steps; i++ {
			switch rapid.IntRange(0, 3).Draw(rt, "op") {
			case 0, 1:
				cur = tid(rapid.IntRange(0, 7).Draw(rt, "tab"))
				n = n.Record(cur)
			case 2:
				var id string
				var ok bool
				before := n
				if n, id, ok = n.Back(isOpen, cur); ok {
					cur = id
					// back then forward returns to the start
					back, _, _ := n.Forward(isOpen, cur)
					if start := before.History[before.Pos]; back.History[back.Pos] != start {
						rt.Fatalf("forward after back landed on %q, want %q", back.History[back.Pos], start)
					}
				}
			case 3:
				var id string
				var ok bool
				if n, id, ok = n.Forward(isOpen, cur); ok {
					cur = id
				}
			}
			if len(n.History) > store.MaxTabHistory {
				rt.Fatalf("history of %d", len(n.History))
			}
			for j := 1; j < len(n.History); j++ {
				if n.History[j] == n.History[j-1] {
					rt.Fatalf("equal neighbours %v", n.History)
				}
			}
			if len(n.History) > 0 && (n.Pos < 0 || n.Pos >= len(n.History)) {
				rt.Fatalf("position %d of %d", n.Pos, len(n.History))
			}
		}
	})
}

func TestHistorySkipsClosedAndDiscardsForward(t *testing.T) {
	var n store.TabNav
	for _, id := range []string{"a", "b", "c"} {
		n = n.Record(id)
	}
	open := func(id string) bool { return id != "b" }
	n, id, ok := n.Back(open, "c")
	if !ok || id != "a" {
		t.Fatalf("back = %q %v", id, ok)
	}
	if _, _, ok := n.Back(open, "a"); ok {
		t.Fatal("nothing before a")
	}
	n = n.Record("d") // another command: entries after the position go
	if want := []string{"a", "d"}; !slices.Equal(n.History, want) {
		t.Fatalf("history %v, want %v", n.History, want)
	}
}
