package keys

import (
	"testing"
	"time"
)

type fakeClock struct{ t time.Time }

func (f *fakeClock) now() time.Time          { return f.t }
func (f *fakeClock) advance(d time.Duration) { f.t = f.t.Add(d) }

func newTestMachine(user map[Action][]string) (*Machine, *fakeClock, Resolved) {
	res, _ := Resolve(Defaults(), user)
	fc := &fakeClock{t: time.Unix(1000, 0)}
	return NewMachine(res, fc.now), fc, res
}

func ch(s string) Chord { return mustSeq(s).Chord }

func TestLeaderMatchRuns(t *testing.T) {
	m, _, _ := newTestMachine(nil)
	if r := m.Handle(CtxSession, ch("ctrl+x")); r.Outcome != Armed {
		t.Fatalf("leader: %+v", r)
	}
	if r := m.Handle(CtxSession, ch("n")); r.Outcome != Run || r.Action != ActSessionNew {
		t.Fatalf("second key: %+v", r)
	}
	if m.IsArmed() {
		t.Fatal("still armed")
	}
}

func TestLeaderNonMatchingCancelsWithoutForwarding(t *testing.T) {
	m, _, _ := newTestMachine(nil)
	m.Handle(CtxHome, ch("ctrl+x"))
	if r := m.Handle(CtxHome, ch("z")); r.Outcome != Cancelled {
		t.Fatalf("got %+v", r)
	}
	// The pending key is discarded: the next plain key is not a sequence.
	if r := m.Handle(CtxHome, ch("n")); r.Outcome != Forward {
		t.Fatalf("got %+v", r)
	}
}

func TestLeaderDeadline(t *testing.T) {
	m, fc, _ := newTestMachine(nil)
	m.Handle(CtxSession, ch("ctrl+x"))
	fc.advance(LeaderTimeout - time.Millisecond)
	if !m.IsArmed() {
		t.Fatal("should still be armed")
	}
	if m.WhichKeyOpen() {
		t.Fatal("panel open before the timeout")
	}
	fc.advance(time.Millisecond)
	// After the timeout the sequence stays pending and the panel opens
	// (Requirement 6.8).
	if !m.IsArmed() || !m.WhichKeyOpen() {
		t.Fatal("should stay armed with the panel open at 2s")
	}
	if !m.Tick() || m.Tick() {
		t.Fatal("Tick should open the panel once")
	}
	if r := m.Handle(CtxSession, ch("n")); r.Outcome != Run || r.Action != ActSessionNew {
		t.Fatalf("late key: %+v", r)
	}
	if m.IsArmed() {
		t.Fatal("still armed after the key")
	}
}

func TestLeaderEscBackspaceAndToggle(t *testing.T) {
	for _, k := range []string{"esc", "backspace"} {
		m, _, _ := newTestMachine(nil)
		m.Handle(CtxSession, ch("ctrl+x"))
		if r := m.Handle(CtxSession, ch(k)); r.Outcome != Cancelled || m.IsArmed() {
			t.Fatalf("%s: %+v armed=%v", k, r, m.IsArmed())
		}
	}
	m, _, _ := newTestMachine(nil)
	if !m.ToggleWhichKey() || !m.IsArmed() || !m.WhichKeyOpen() || len(m.Pending()) == 0 {
		t.Fatal("toggle should open the panel and arm the leader")
	}
	if r := m.Handle(CtxSession, ch("n")); r.Outcome != Run {
		t.Fatalf("key after toggle: %+v", r)
	}
	m.ToggleWhichKey()
	if m.ToggleWhichKey() || m.IsArmed() {
		t.Fatal("second toggle should close the panel")
	}
	m.SetTimeout(500 * time.Millisecond)
	m.Handle(CtxSession, ch("ctrl+x"))
	if m.Timeout() != 500*time.Millisecond || m.Deadline().IsZero() {
		t.Fatal("custom timeout not used")
	}
}

func TestLeaderSessionActionNotRunInHome(t *testing.T) {
	m, _, _ := newTestMachine(nil)
	m.Handle(CtxHome, ch("ctrl+x"))
	if r := m.Handle(CtxHome, ch("u")); r.Outcome != Cancelled {
		t.Fatalf("undo in home: %+v", r)
	}
}

func TestDialogCapturesAllKeys(t *testing.T) {
	m, _, _ := newTestMachine(nil)
	for _, k := range []string{"ctrl+x", "ctrl+p", "n", "enter", "tab", "ctrl+u"} {
		if r := m.Handle(CtxDialog, ch(k)); r.Outcome != Captured || r.Action != "" {
			t.Fatalf("%s: %+v", k, r)
		}
	}
	if r := m.Handle(CtxDialog, ch("esc")); r.Outcome != Captured || r.Action != ActDialogCancel {
		t.Fatalf("esc: %+v", r)
	}
	if m.IsArmed() {
		t.Fatal("dialog must not arm the leader")
	}
	// Opening a dialog discards a pending leader key.
	m.Handle(CtxSession, ch("ctrl+x"))
	m.Handle(CtxDialog, ch("a"))
	if r := m.Handle(CtxSession, ch("n")); r.Outcome != Forward {
		t.Fatalf("got %+v", r)
	}
}

func TestIdleKeys(t *testing.T) {
	m, _, _ := newTestMachine(nil)
	if r := m.Handle(CtxGlobal, ch("ctrl+p")); r.Outcome != Run || r.Action != ActPalette {
		t.Fatalf("%+v", r)
	}
	// In the Composer contexts ctrl+p belongs to the suggestion list first; the
	// root falls back to the palette when no list is shown.
	if r := m.Handle(CtxSession, ch("ctrl+p")); r.Outcome != Run || r.Action != ActAutocompletePrev {
		t.Fatalf("%+v", r)
	}
	if r := m.Handle(CtxSession, ch("super+k")); r.Outcome != Run || r.Action != ActPalette {
		t.Fatalf("%+v", r)
	}
	if r := m.Handle(CtxSession, ch("a")); r.Outcome != Forward {
		t.Fatalf("%+v", r)
	}
	if r := m.Handle(CtxHome, ch("pgup")); r.Outcome != Forward {
		t.Fatalf("session-only key in home: %+v", r)
	}
}

func TestUserLeaderOverride(t *testing.T) {
	m, _, _ := newTestMachine(map[Action][]string{ActLeader: {"ctrl+b"}})
	if r := m.Handle(CtxSession, ch("ctrl+x")); r.Outcome == Armed {
		t.Fatal("old leader still arms")
	}
	if r := m.Handle(CtxSession, ch("ctrl+b")); r.Outcome != Armed {
		t.Fatalf("%+v", r)
	}
}

func TestPaletteRanking(t *testing.T) {
	_, _, res := newTestMachine(nil)
	all := Palette(res, "")
	visible := 0 // groups can hide actions from the palette
	for _, info := range Registry() {
		if !Hidden(info.Action) {
			visible++
		}
	}
	if len(all.Items) != visible || all.Empty {
		t.Fatalf("empty query: %d items, want %d", len(all.Items), visible)
	}
	if all.Items[0].Action != Registry()[0].Action {
		t.Fatal("empty query must keep registry order")
	}
	r := Palette(res, "NEW SES")
	if len(r.Items) == 0 || r.Items[0].Action != ActSessionNew {
		t.Fatalf("got %+v", r.Items)
	}
	if r.Items[0].Key != "<leader>n" {
		t.Fatalf("key %q", r.Items[0].Key)
	}
	// Prefix match outranks a later-word match.
	r = Palette(res, "model")
	if r.Items[0].Action != ActModelList {
		t.Fatalf("got %v first", r.Items[0].Action)
	}
	for i := 1; i < len(r.Items); i++ {
		if r.Items[i].Score > r.Items[i-1].Score {
			t.Fatal("not sorted by score")
		}
	}
	if e := Palette(res, "zzzzqq"); !e.Empty || len(e.Items) != 0 {
		t.Fatalf("expected empty state: %+v", e)
	}
}

func TestPaletteAndHelpUseResolvedKeys(t *testing.T) {
	_, _, res := newTestMachine(map[Action][]string{ActThemeList: {"alt+t"}})
	var got string
	for _, it := range Palette(res, "theme").Items {
		if it.Action == ActThemeList {
			got = it.Key
		}
	}
	if got != "alt+t" {
		t.Fatalf("palette key %q", got)
	}
	var found bool
	for _, h := range Help(res) {
		if h.Action == ActThemeList {
			found = true
			if len(h.Keys) == 0 || h.Keys[0] != "alt+t" {
				t.Fatalf("help keys %v", h.Keys)
			}
		}
	}
	if !found || len(Help(res)) != len(Registry()) {
		t.Fatal("help incomplete")
	}
}

func TestPendingListsCompletionsOnlyWhileArmed(t *testing.T) {
	res, _ := Resolve(Defaults(), nil)
	now := time.Unix(0, 0)
	m := NewMachine(res, func() time.Time { return now })
	if m.Pending() != nil {
		t.Fatal("idle machine has pending completions")
	}
	m.Handle(CtxSession, res.Leader())
	if m.Pending() != nil {
		t.Fatal("the panel opened before the timeout or a chord")
	}
	now = now.Add(LeaderTimeout)
	m.Tick()
	found := map[string]Action{}
	for _, c := range m.Pending() {
		found[c.Key] = c.Action
		if c.Title == "" {
			t.Errorf("%s has no title", c.Key)
		}
	}
	if found["1"] != ActTabSlot1 || found["n"] != ActSessionNew || found["right"] != ActPaneFocusRight {
		t.Errorf("missing completions: %v", found)
	}
}
