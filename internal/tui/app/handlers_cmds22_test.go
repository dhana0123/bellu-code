package app

import (
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

func TestClearSessionClosesTabAndGoesHome(t *testing.T) {
	s := newTabsShell(t, "top", false)
	s.openSessions("a", "b")
	s.SendAll(RunAction{keys.ActSessionClear})
	st := s.State()
	if st.Route.Kind != store.RouteHome {
		t.Fatalf("route %+v", st.Route)
	}
	if got := strings.Join(st.TabNav.Items, ","); got != "a" {
		t.Fatalf("tabs %q, want a (b closed)", got)
	}
	// The closed session can be opened again.
	s.SendAll(RunAction{keys.ActTabReopen})
	if s.State().Route.SessionID != "b" {
		t.Fatalf("reopen: %+v", s.State().Route)
	}
}

func TestClearSessionWithoutSessionToasts(t *testing.T) {
	m := &Model{}
	m.st = store.NewState()
	out := clearSession(m, Env{State: m.st, Now: time.Now()}, keys.ActSessionClear)
	if len(out.Msgs) != 1 {
		t.Fatalf("%+v", out)
	}
	if ts, ok := out.Msgs[0].(store.ToastShown); !ok || ts.Text != "No session is open." {
		t.Fatalf("%+v", out.Msgs[0])
	}
}

func TestTodoCommandsHideAndShow(t *testing.T) {
	items := []store.TodoItem{{Content: "a", Status: "completed"}, {Content: "b", Status: "pending"}}
	old := store.TodoSource
	store.TodoSource = func(store.State, string) []store.TodoItem { return items }
	defer func() { store.TodoSource = old; store.ShowCompletedTodos("s1") }()
	st := store.NewState()
	st.Route = store.Route{Kind: store.RouteSession, SessionID: "s1"}
	env := Env{State: st, Now: time.Now()}
	toast := func(o Outcome) string { return o.Msgs[0].(store.ToastShown).Text }

	if got := toast(showCompletedTodos(nil, env, keys.ActTodosShowCompleted)); got != "No completed todos are hidden" {
		t.Fatal(got)
	}
	if got := toast(clearCompletedTodos(nil, env, keys.ActTodosClearCompleted)); got != "Completed todos hidden" {
		t.Fatal(got)
	}
	if vis := store.VisibleTodos(st, "s1", items); len(vis) != 1 || vis[0].Content != "b" {
		t.Fatalf("visible %+v", vis)
	}
	if got := toast(showCompletedTodos(nil, env, keys.ActTodosShowCompleted)); got != "Completed todos shown" {
		t.Fatal(got)
	}
	if vis := store.VisibleTodos(st, "s1", items); len(vis) != 2 {
		t.Fatalf("visible %+v", vis)
	}
	items = []store.TodoItem{{Content: "b", Status: "pending"}}
	if got := toast(clearCompletedTodos(nil, env, keys.ActTodosClearCompleted)); got != "No completed todos" {
		t.Fatal(got)
	}
}

func TestDebugInfoArgsAndDialog(t *testing.T) {
	m := &Model{goos: "linux", getenv: func(k string) string {
		return map[string]string{"TERM_PROGRAM": "kitty", "COLORTERM": "truecolor", "OPENAI_API_KEY": "sk-secret"}[k]
	}}
	m.st = store.NewState()
	m.st.Prefs = prefs.Default()
	m.st.Size = store.Size{Width: 100, Height: 30}
	m.st.Route = store.Route{Kind: store.RouteSession, SessionID: "s1"}
	m.st.Sessions["s1"] = &store.SessionState{Meta: wire.SessionInfo{ID: "s1", Model: &wire.ModelRef{ProviderID: "p", ModelID: "m"}}}
	out := openDebugInfo(m, Env{State: m.st, Now: time.Now()}, keys.ActDebugInfo)
	if len(out.Effects) != 1 || out.Effects[0].Kind != effDebugInfo {
		t.Fatalf("%+v", out)
	}
	a := out.Effects[0].Args
	if a["terminal"] != "kitty" || a["color_depth"] != "24-bit" || a["size"] != "100x30" || a["session"] != "s1" || a["model"] != "p/m" || a["os"] != "linux" {
		t.Fatalf("args %v", a)
	}
	for _, v := range a {
		if strings.Contains(v, "sk-secret") {
			t.Fatal("environment value leaked")
		}
	}
	out2, ok := runMsgHandlerForTest("debug_info", m, DebugReady{Args: a})
	if !ok || len(out2.Msgs) != 1 || out2.Msgs[0].(store.DialogOpened).Dialog.Kind != dialogs.KindDebug {
		t.Fatalf("%+v %v", out2, ok)
	}
}

func runMsgHandlerForTest(name string, m *Model, msg any) (Outcome, bool) {
	ext.mu.RLock()
	defer ext.mu.RUnlock()
	for _, h := range ext.msgs {
		if h.name == name {
			return h.fn(m, Env{State: m.st}, msg)
		}
	}
	return Outcome{}, false
}
