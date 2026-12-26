package keys

import "testing"

func TestTerminalActionsHaveDistinctDefaults(t *testing.T) {
	res, diags := Resolve(Defaults(), nil)
	for _, d := range diags {
		if d.Action == ActTerminalToggle || d.Action == ActTerminalHide || d.Action == ActTerminalFullscreen ||
			d.Action == ActTerminalSelect || d.Action == ActTerminalNew || d.Action == ActTerminalTabs {
			t.Errorf("diagnostic for a terminal action: %v", d)
		}
	}
	want := map[Action]struct {
		ctx Context
		key string
	}{
		ActTerminalToggle:     {CtxSession, "<leader>~"},
		ActTerminalHide:       {CtxDialog, "alt+`"},
		ActTerminalFullscreen: {CtxDialog, "alt+="},
		ActTerminalSelect:     {CtxDialog, "alt+;"},
		ActTerminalNew:        {CtxDialog, "alt+'"},
		ActTerminalTabs:       {CtxDialog, "alt+-"},
	}
	seen := map[string]Action{}
	for _, b := range Defaults() {
		if w, ok := want[b.Action]; ok && !b.Fallback {
			if b.Ctx != w.ctx || len(b.Seqs) != 1 || b.Seqs[0].String() != w.key {
				t.Errorf("%s bound to %v in %s, want %s in %s", b.Action, b.Seqs, b.Ctx, w.key, w.ctx)
			}
		}
		for _, s := range b.Seqs {
			k := string(b.Ctx) + " " + s.String()
			if prev, dup := seen[k]; dup && prev != b.Action {
				t.Errorf("%s and %s share %s", prev, b.Action, k)
			}
			seen[k] = b.Action
		}
	}
	for a := range want {
		if !Known(a) || Title(a) == "" || res.Display(a) == "" {
			t.Errorf("%s: known=%v title=%q key=%q", a, Known(a), Title(a), res.Display(a))
		}
	}
}

func TestDialogContextResolvesTheTerminalKeys(t *testing.T) {
	res, _ := Resolve(Defaults(), nil)
	for key, want := range map[string]Action{
		"alt+`": ActTerminalHide, "alt+=": ActTerminalFullscreen, "alt+;": ActTerminalSelect,
		"alt+'": ActTerminalNew, "alt+-": ActTerminalTabs, "ctrl+]": ActTerminalClose,
	} {
		c, err := ParseChord(key)
		if err != nil {
			t.Fatal(err)
		}
		if got, ok := res.LookupExact(CtxDialog, KeySeq{Chord: c}); !ok || got != want {
			t.Errorf("%s resolves to %q, want %q", key, got, want)
		}
	}
}
