package keys

import "testing"

func TestComposerActionsAreBoundWithoutConflicts(t *testing.T) {
	want := map[Action]string{
		ActComposerQueue: "<leader>return", ActComposerPaste: "ctrl+v",
	}
	res, warns := Resolve(Defaults(), nil)
	if len(warns) != 0 {
		t.Fatalf("warnings: %v", warns)
	}
	for a, key := range want {
		seq, err := ParseSeq(key)
		if err != nil {
			t.Fatal(err)
		}
		for _, ctx := range []Context{CtxGlobal, CtxHome, CtxSession} {
			if got, ok := res.Lookup(ctx, seq); !ok || got != a {
				t.Errorf("%s in %s resolves to %q, want %s", key, ctx, got, a)
			}
		}
	}
	// Clear input shares ctrl+c with exit: the Composer contexts own the chord
	// and the root exits when the Composer is empty.
	for ctx, want := range map[Context]Action{CtxGlobal: ActExit, CtxHome: ActComposerClear, CtxSession: ActComposerClear} {
		if got, ok := res.Lookup(ctx, mustSeq("ctrl+c")); !ok || got != want {
			t.Errorf("ctrl+c in %s resolves to %q, want %s", ctx, got, want)
		}
	}
	// The dropped paste fallback and clear chord are gone (Requirement 3.4).
	for _, k := range []string{"alt+v", "ctrl+l"} {
		if got, ok := res.Lookup(CtxSession, mustSeq(k)); ok {
			t.Errorf("%s still resolves to %q", k, got)
		}
	}
}
