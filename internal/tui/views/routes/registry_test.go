package routes

import (
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

type stub struct{}

func (stub) Render(_ app.Env, _, h int) []string             { return make([]string, h) }
func (stub) Key(app.Env, dialogs.Key) app.Outcome            { return app.Outcome{} }
func (stub) Action(app.Env, keys.Action) (app.Outcome, bool) { return app.Outcome{}, false }

func TestRegisterAndInstall(t *testing.T) {
	registry.mu.Lock()
	saved := registry.m
	registry.m = map[string]Factory{}
	registry.mu.Unlock()
	t.Cleanup(func() { registry.mu.Lock(); registry.m = saved; registry.mu.Unlock() })

	f := Factory(func() app.View { return stub{} })
	Register("stats", f)
	Register("diff", f)
	if ids := IDs(); len(ids) != 2 || ids[0] != "diff" {
		t.Fatalf("ids %v", ids)
	}
	reg := app.NewRegistry()
	reg.Page("diff", stub{})
	Install(reg)
	if !reg.HasPage("stats") || !reg.HasPage("diff") {
		t.Fatal("pages missing")
	}
	for name, fn := range map[string]func(){
		"dup": func() { Register("stats", f) }, "nil": func() { Register("x", nil) }, "empty": func() { Register("", f) },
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
