package routes

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/views/panels"
)

func plain(rows []string) string {
	var out []string
	for _, r := range rows {
		var b strings.Builder
		for i := 0; i < len(r); i++ {
			if r[i] == 0x1b {
				for i < len(r) && r[i] != 'm' {
					i++
				}
				continue
			}
			b.WriteByte(r[i])
		}
		out = append(out, b.String())
	}
	return strings.Join(out, "\n")
}

func key(chord string) dialogs.Key {
	c, _ := keys.ParseChord(chord)
	return dialogs.Key{Chord: c}
}

func sessionRoute() store.Route { return store.Route{Kind: store.RouteSession, SessionID: "s1"} }

func TestBuiltInScreensRegistered(t *testing.T) {
	ids := strings.Join(IDs(), ",")
	for _, id := range []string{app.PageStats, app.PageGallery} {
		if !strings.Contains(ids, id) {
			t.Errorf("%s not registered in %s", id, ids)
		}
	}
	if app.NotFoundScreen == nil {
		t.Fatal("not found screen hook unset")
	}
}

func TestStatsLoadsAndShowsFigures(t *testing.T) {
	v := &Stats{}
	out := v.Message(app.Env{}, app.RouteChange{From: sessionRoute(), To: store.Route{Kind: store.RoutePage, Page: app.PageStats}})
	if len(out.Effects) != 1 || out.Effects[0].Kind != panels.EffLoad || out.Effects[0].Args["session_id"] != "s1" {
		t.Fatalf("effects %+v", out.Effects)
	}
	if !strings.Contains(plain(v.Render(app.Env{}, 60, 20)), "Loading") {
		t.Fatal("loading state missing")
	}
	// An answer for another request is not taken.
	v.Message(app.Env{}, panels.Loaded{Panel: panels.KindContext, SessionID: "s1", Req: "list"})
	st := api.SessionStats{UserMessages: 3, AssistantMessages: 4, Input: 1200, Output: 300, Reasoning: 50,
		CacheRead: 700, CacheWrite: 80, Cost: 0.0123, Model: "m1", Provider: "p1"}
	v.Message(app.Env{}, panels.Loaded{Panel: panels.KindContext, SessionID: "s1", Req: statsReq, Data: panels.ContextData{Stats: &st}})
	got := plain(v.Render(app.Env{}, 60, 20))
	for _, want := range []string{"Stats", "User messages", "3", "Assistant messages", "4", "1200", "300", "50", "700", "80", "$0.0123", "p1/m1"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	for _, r := range v.Render(app.Env{}, 30, 20) {
		if render.Width(r) > 30 {
			t.Errorf("row too wide: %q", r)
		}
	}
}

func TestStatsFailureAndCancel(t *testing.T) {
	v := &Stats{}
	v.Message(app.Env{}, app.RouteChange{From: sessionRoute(), To: store.Route{Kind: store.RoutePage, Page: app.PageStats}})
	v.Message(app.Env{}, panels.Failed{Panel: panels.KindContext, SessionID: "s1", Req: statsReq, Err: "boom"})
	if got := plain(v.Render(app.Env{}, 60, 20)); !strings.Contains(got, "boom") {
		t.Fatalf("error not shown:\n%s", got)
	}
	out := v.Key(app.Env{}, key("esc"))
	if len(out.Msgs) != 1 || out.Msgs[0].(store.Navigate).Route != sessionRoute() {
		t.Fatalf("cancel returned %+v", out.Msgs)
	}
	if out := v.Key(app.Env{}, key("x")); len(out.Msgs) != 0 {
		t.Fatal("another key left the screen")
	}
}

func TestNotFoundScreen(t *testing.T) {
	v := app.NotFoundScreen("plugin.demo")
	rows := v.Render(app.Env{}, 60, 12)
	got := plain(rows)
	if !strings.Contains(got, "Screen not found: plugin.demo") || !strings.Contains(got, BackToHome) {
		t.Fatalf("screen:\n%s", got)
	}
	home := store.Navigate{Route: store.Route{Kind: store.RouteHome}}
	for name, out := range map[string]app.Outcome{
		"enter": v.Key(app.Env{}, key("enter")),
		"esc":   v.Key(app.Env{}, key("esc")),
	} {
		if len(out.Msgs) != 1 || out.Msgs[0] != home {
			t.Errorf("%s: %+v", name, out.Msgs)
		}
	}
	if out, ok := v.Action(app.Env{}, keys.ActSubmit); !ok || len(out.Msgs) != 1 {
		t.Error("submit action does not open Home")
	}
	y := -1
	for i, r := range strings.Split(got, "\n") {
		if strings.Contains(r, BackToHome) {
			y = i
		}
	}
	if out := v.(app.MouseView).Mouse(app.Env{}, dialogs.Mouse{X: 3, Y: y}); len(out.Msgs) != 1 {
		t.Error("click on the action does not open Home")
	}
	if out := v.(app.MouseView).Mouse(app.Env{}, dialogs.Mouse{X: 3, Y: 0}); len(out.Msgs) != 0 {
		t.Error("click elsewhere opened Home")
	}
}

func TestGalleryShowsEverySample(t *testing.T) {
	g := &Gallery{}
	got := plain(g.Render(app.Env{}, 80, 200))
	for _, want := range []string{"Info:", "Success:", "Warning:", "Error:", "Spinner", "Session tabs", "[2 Review]",
		"pending", "critical", "informational", "@@ -1,3 +1,4 @@", "Leader", "Something went wrong"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	// Scrolling is bounded and Esc leaves for the screen it came from.
	g.Message(app.Env{}, app.RouteChange{From: sessionRoute(), To: store.Route{Kind: store.RoutePage, Page: app.PageGallery}})
	g.Render(app.Env{}, 80, 10)
	for i := 0; i < 100; i++ {
		g.Action(app.Env{}, keys.ActHistoryNext)
	}
	if g.top > g.rows-g.view || g.top < 0 {
		t.Fatalf("top %d of %d rows, view %d", g.top, g.rows, g.view)
	}
	if out := g.Key(app.Env{}, key("esc")); out.Msgs[0].(store.Navigate).Route != sessionRoute() {
		t.Fatalf("esc: %+v", out.Msgs)
	}
}
