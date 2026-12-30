package dialogs

import (
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/store"
)

func TestRegisterDialogFactories(t *testing.T) {
	factories.mu.Lock()
	saved := factories.m
	factories.m = map[store.DialogKind]Factory{}
	factories.mu.Unlock()
	t.Cleanup(func() { factories.mu.Lock(); factories.m = saved; factories.mu.Unlock() })

	f := func(Env, store.DialogState) *Entry { return nil }
	Register("zz", f)
	Register("aa", f)
	if got := Registered(); len(got) != 2 || got[0] != "aa" || got[1] != "zz" {
		t.Fatalf("registered %v", got)
	}
	if _, ok := Lookup("aa"); !ok {
		t.Fatal("lookup failed")
	}
	for name, fn := range map[string]func(){
		"dup": func() { Register("aa", f) }, "nil": func() { Register("bb", nil) }, "empty": func() { Register("", f) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: expected a panic", name)
				}
			}()
			fn()
		}()
	}
}
