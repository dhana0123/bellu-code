package keys

import "testing"

// Requirement 19.1: unit tests for default, user override and conflict
// resolution. These cover cases keys_test.go does not.

func TestResolveEmptyListUnbindsAction(t *testing.T) {
	r, diags := Resolve(Defaults(), map[Action][]string{ActPalette: {}})
	if len(diags) != 0 {
		t.Fatalf("diags: %v", diags)
	}
	if got := r.Display(ActPalette); got != "" {
		t.Errorf("Display = %q, want empty", got)
	}
	if len(r.Keys(ActPalette)) != 0 {
		t.Errorf("Keys = %v, want none", r.Keys(ActPalette))
	}
	if _, ok := r.Lookup(CtxSession, mustSeq("ctrl+p")); ok {
		t.Error("ctrl+p still bound after unbinding")
	}
}

func TestResolveUnbindFreesKeyForOthers(t *testing.T) {
	r, diags := Resolve(Defaults(), map[Action][]string{
		ActPalette:    {},
		ActSessionNew: {"ctrl+p"},
	})
	if len(diags) != 0 {
		t.Fatalf("diags: %v", diags)
	}
	if a, ok := r.Lookup(CtxGlobal, mustSeq("ctrl+p")); !ok || a != ActSessionNew {
		t.Errorf("lookup = %v %v", a, ok)
	}
}

func TestResolveNilAndEmptyOverridesEqualDefaults(t *testing.T) {
	a, _ := Resolve(Defaults(), nil)
	b, _ := Resolve(Defaults(), map[Action][]string{})
	for _, d := range Defaults() {
		if d.Fallback {
			continue
		}
		if a.Display(d.Action) != b.Display(d.Action) || a.Display(d.Action) != d.Seqs[0].String() {
			t.Errorf("%s: %q vs %q vs default %q", d.Action, a.Display(d.Action), b.Display(d.Action), d.Seqs[0])
		}
	}
}

func TestResolveDoesNotMutateDefaults(t *testing.T) {
	before := Defaults()
	Resolve(before, map[Action][]string{ActPalette: {"alt+p"}, ActHelp: {"<leader>q"}})
	after := Defaults()
	for i := range before {
		if len(before[i].Seqs) != len(after[i].Seqs) || !before[i].Seqs[0].Equal(after[i].Seqs[0]) {
			t.Errorf("binding %d (%s) mutated", i, before[i].Action)
		}
	}
}

func TestResolveMultipleKeysPrimaryFirst(t *testing.T) {
	r, diags := Resolve(Defaults(), map[Action][]string{ActPalette: {"alt+p", "alt+k"}})
	if len(diags) != 0 {
		t.Fatal(diags)
	}
	got := r.Keys(ActPalette)
	if len(got) != 2 || got[0] != "alt+p" || got[1] != "alt+k" {
		t.Errorf("Keys = %v", got)
	}
}

func TestResolveOneInvalidKeyKeepsDefaultForWholeAction(t *testing.T) {
	r, diags := Resolve(Defaults(), map[Action][]string{ActPalette: {"alt+p", "ctrl+"}})
	if len(diags) != 1 || diags[0].Kind != Invalid || diags[0].Key != "ctrl+" {
		t.Fatalf("diags: %v", diags)
	}
	if got := r.Keys(ActPalette); len(got) != 1 || got[0] != "ctrl+p" {
		t.Errorf("Keys = %v, want default only", got)
	}
}

func TestResolveSameKeyTwiceForOneActionIsNotConflict(t *testing.T) {
	_, diags := Resolve(Defaults(), map[Action][]string{ActPalette: {"alt+p", "alt+p"}})
	if len(diags) != 0 {
		t.Fatalf("diags: %v", diags)
	}
}

func TestResolveConflictMessageNamesActionsKeyAndContext(t *testing.T) {
	_, diags := Resolve(Defaults(), map[Action][]string{ActSessionNew: {"ctrl+h"}, ActHelp: {"ctrl+h"}})
	if len(diags) != 1 {
		t.Fatalf("diags: %v", diags)
	}
	d := diags[0]
	if d.Context != CtxGlobal || d.String() != d.Message || d.Message == "" {
		t.Errorf("diag: %+v", d)
	}
	for _, want := range []string{string(ActSessionNew), string(ActHelp), "ctrl+h"} {
		if !contains(d.Message, want) {
			t.Errorf("message %q lacks %q", d.Message, want)
		}
	}
}

func TestResolveSameKeyInDifferentContextIsNotConflict(t *testing.T) {
	// session.page.up is session-scoped; moving dialog.cancel there is a
	// different context, so no conflict.
	_, diags := Resolve(Defaults(), map[Action][]string{ActDialogCancel: {"pgup"}})
	if len(diags) != 0 {
		t.Fatalf("diags: %v", diags)
	}
}

func TestResolveLeaderOverride(t *testing.T) {
	r, diags := Resolve(Defaults(), map[Action][]string{ActLeader: {"ctrl+g"}})
	if len(diags) != 0 {
		t.Fatal(diags)
	}
	if got := r.Leader(); got != mustSeq("ctrl+g").Chord {
		t.Errorf("Leader = %v, want ctrl+g", got)
	}
	if r.Display(ActLeader) != "ctrl+g" {
		t.Errorf("Display = %q", r.Display(ActLeader))
	}
	// Leader sequences are unaffected by the new chord.
	if r.Display(ActSessionNew) != "<leader>n" {
		t.Errorf("session.new = %q", r.Display(ActSessionNew))
	}
}

func TestResolveLeaderCannotUseLeaderSequence(t *testing.T) {
	r, diags := Resolve(Defaults(), map[Action][]string{ActLeader: {"<leader>x"}})
	if len(diags) != 1 || diags[0].Kind != Invalid || diags[0].Action != ActLeader {
		t.Fatalf("diags: %v", diags)
	}
	if r.Leader() != mustSeq("ctrl+x").Chord {
		t.Errorf("Leader = %v, want default", r.Leader())
	}
}

func TestResolveLeaderUnbound(t *testing.T) {
	// Current behavior: an empty list leaves the leader binding without
	// sequences, and Leader() falls back to ctrl+x.
	r, diags := Resolve(Defaults(), map[Action][]string{ActLeader: {}})
	if len(diags) != 0 {
		t.Fatal(diags)
	}
	if r.Display(ActLeader) != "" {
		t.Errorf("Display = %q, want empty", r.Display(ActLeader))
	}
	if r.Leader() != mustSeq("ctrl+x").Chord {
		t.Errorf("Leader = %v, want ctrl+x fallback", r.Leader())
	}
}

// Documents current behavior. The newline fallback binds ctrl+j in the global
// context. When the leader is overridden to ctrl+j, the leader is processed
// first and owns the key, so the fallback collides with it. Resolve reports a
// conflict (A = leader, B = newline) and, because the later binding keeps its
// default, removes ctrl+j from the leader. The leader then has no sequence and
// Leader() returns the built-in ctrl+x, while ctrl+j resolves to the newline
// fallback. The override is therefore effectively discarded.
func TestResolveLeaderOverrideCollidesWithNewlineFallback(t *testing.T) {
	r, diags := Resolve(Defaults(), map[Action][]string{ActLeader: {"ctrl+j"}})
	if len(diags) != 1 {
		t.Fatalf("diags: %v", diags)
	}
	d := diags[0]
	if d.Kind != Conflict || d.A != ActLeader || d.B != ActNewline || d.Key != "ctrl+j" || d.Context != CtxGlobal {
		t.Errorf("diag: %+v", d)
	}
	if a, ok := r.Lookup(CtxSession, mustSeq("ctrl+j")); !ok || a != ActNewline {
		t.Errorf("ctrl+j -> %v %v, want newline", a, ok)
	}
	if got := r.Display(ActLeader); got != "" {
		t.Errorf("leader Display = %q, want empty", got)
	}
	if got := r.Leader(); got != mustSeq("ctrl+x").Chord {
		t.Errorf("Leader = %v, want ctrl+x fallback", got)
	}
	if got := r.Display(ActNewline); got != "shift+enter" {
		t.Errorf("newline primary = %q", got)
	}
}

func TestResolveOverridingNewlineKeepsFallback(t *testing.T) {
	r, diags := Resolve(Defaults(), map[Action][]string{ActNewline: {"alt+enter"}})
	if len(diags) != 0 {
		t.Fatal(diags)
	}
	if got := r.Keys(ActNewline); len(got) != 2 || got[0] != "alt+enter" || got[1] != "ctrl+j" {
		t.Errorf("Keys = %v, want primary then fallback", got)
	}
}

func TestResolveOverrideCollidingWithFallbackKey(t *testing.T) {
	// Palette precedes newline in registry order, so palette owns ctrl+j first
	// and loses it to the newline fallback, which keeps its default.
	r, diags := Resolve(Defaults(), map[Action][]string{ActPalette: {"ctrl+j"}})
	if len(diags) != 1 || diags[0].Kind != Conflict || diags[0].A != ActPalette || diags[0].B != ActNewline {
		t.Fatalf("diags: %v", diags)
	}
	if a, _ := r.Lookup(CtxGlobal, mustSeq("ctrl+j")); a != ActNewline {
		t.Errorf("ctrl+j -> %s", a)
	}
	if r.Display(ActPalette) != "" {
		t.Errorf("palette Display = %q, want empty (lost the contested key)", r.Display(ActPalette))
	}
}

func TestLookupSpecificContextBeatsGlobal(t *testing.T) {
	r, _ := Resolve(Defaults(), nil)
	if a, ok := r.Lookup(CtxSession, mustSeq("esc")); !ok || a != ActInterrupt {
		t.Errorf("session esc -> %v %v", a, ok)
	}
	if a, ok := r.Lookup(CtxDialog, mustSeq("esc")); !ok || a != ActDialogCancel {
		t.Errorf("dialog esc -> %v %v", a, ok)
	}
	if _, ok := r.LookupExact(CtxGlobal, mustSeq("esc")); ok {
		t.Error("LookupExact matched esc in global")
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
