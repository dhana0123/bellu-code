package panels

import (
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

func TestRegisterPanelFactories(t *testing.T) {
	registry.mu.Lock()
	saved := registry.m
	registry.m = map[store.DialogKind]Factory{}
	registry.mu.Unlock()
	t.Cleanup(func() { registry.mu.Lock(); registry.m = saved; registry.mu.Unlock() })

	f := Factory(func(dialogs.Env, store.DialogState) *dialogs.Entry { return nil })
	Register("p2", f)
	Register("p1", f)
	if got := Registered(); len(got) != 2 || got[0] != "p1" {
		t.Fatalf("registered %v", got)
	}
	if _, ok := Lookup("p2"); !ok {
		t.Fatal("lookup failed")
	}
	for name, fn := range map[string]func(){
		"dup": func() { Register("p1", f) }, "nil": func() { Register("p3", nil) },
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
