package keys

import "testing"

func TestComposerActionsAreBoundWithoutConflicts(t *testing.T) {
	want := map[Action]string{
		ActComposerClear: "ctrl+l", ActComposerQueue: "<leader>return",
		ActComposerPaste: "ctrl+v",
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
	if seq, _ := ParseSeq("alt+v"); true {
		if got, ok := res.Lookup(CtxSession, seq); !ok || got != ActComposerPaste {
			t.Errorf("alt+v fallback resolves to %q", got)
		}
	}
}
