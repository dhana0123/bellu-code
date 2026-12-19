package httpapi

import (
	"context"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/plugin"
)

type statusPlugins struct{ dir, sid string }

func (statusPlugins) Statuses() []plugin.Status { return nil }
func (s *statusPlugins) ComposerStatus(_ context.Context, sid, dir string) []plugin.StatusItem {
	s.sid, s.dir = sid, dir
	return []plugin.StatusItem{{Plugin: "p", ID: "x", Text: "hi", Severity: "info"}}
}

func TestComposerStatusRoute(t *testing.T) {
	e := newEnv(t)
	sp := &statusPlugins{}
	e.core.d.Plugins = sp
	if rec := e.do("GET", "/api/session/nope/composer-status", ""); rec.Code != 404 {
		t.Fatalf("unknown session: %d", rec.Code)
	}
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	rec := e.do("GET", "/api/session/"+s.ID+"/composer-status", "")
	if rec.Code != 200 {
		t.Fatalf("code %d %s", rec.Code, rec.Body)
	}
	if got := decode[ComposerStatusResult](t, rec); len(got.Items) != 1 || got.Items[0].Text != "hi" {
		t.Fatalf("items %+v", got.Items)
	}
	if sp.sid != s.ID || sp.dir == "" {
		t.Fatalf("called with %q %q", sp.sid, sp.dir)
	}
}
