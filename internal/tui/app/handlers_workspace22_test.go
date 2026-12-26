package app

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// wsCore is a Core double for the workspace effects: it records method, path
// and body of each request and answers from reply.
func wsCore(t *testing.T, reply func(w http.ResponseWriter, r *http.Request)) (*Runner, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		hits = append(hits, r.Method+" "+r.URL.RequestURI()+" "+strings.TrimSpace(string(b)))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		reply(w, r)
	}))
	t.Cleanup(srv.Close)
	c, err := api.New(srv.URL, "bellucode", "pw")
	if err != nil {
		t.Fatal(err)
	}
	return &Runner{API: c}, &hits
}

func wsFail(w http.ResponseWriter, status int, msg string) {
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`{"error":{"code":"x","message":"` + msg + `"}}`))
}

func TestWsCheckReadsTheDiffAndReturnsTheFiles(t *testing.T) {
	r, hits := wsCore(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"mode":"git","files":[{"path":"a.go","status":"modified","additions":3,"deletions":1}]}`))
	})
	out := r.Run(context.Background(), store.NewEffect(dialogs.EffWsCheck,
		"op", dialogs.WsOpSession, "session_id", "ses_1", "directory", "/w/a"))
	c, ok := out[0].(dialogs.WsChecked)
	if !ok || c.Err != "" || len(c.Files) != 1 || c.Files[0].Path != "a.go" || c.Directory != "/w/a" {
		t.Fatalf("%+v", out)
	}
	if got := (*hits)[0]; !strings.HasPrefix(got, "GET /api/session/ses_1/diff") {
		t.Fatalf("request %q", got)
	}
}

func TestWsCheckFailureCarriesTheCoreMessage(t *testing.T) {
	r, _ := wsCore(t, func(w http.ResponseWriter, _ *http.Request) { wsFail(w, 404, "no such session") })
	out := r.Run(context.Background(), store.NewEffect(dialogs.EffWsCheck, "op", dialogs.WsOpSession, "session_id", "ses_1"))
	if c := out[0].(dialogs.WsChecked); c.Err != "no such session" {
		t.Fatalf("%+v", c)
	}
}

func TestWsMovePatchesTheDirectoryAndToastsOrKeepsTheSession(t *testing.T) {
	r, hits := wsCore(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"id":"ses_1","directory":"/w/a"}`))
	})
	out := r.Run(context.Background(), store.NewEffect(dialogs.EffWsMove, "session_id", "ses_1", "directory", "/w/a"))
	if got := (*hits)[0]; got != `PATCH /api/session/ses_1/directory {"directory":"/w/a"}` {
		t.Fatalf("request %q", got)
	}
	if _, ok := out[0].(store.SessionUpdated); !ok {
		t.Fatalf("%+v", out)
	}
	if tt, ok := out[1].(store.ToastShown); !ok || tt.Text != "Session moved to /w/a" || tt.Level != store.ToastSuccess {
		t.Fatalf("%+v", out[1])
	}
	// The project folder is an empty directory.
	_ = r.Run(context.Background(), store.NewEffect(dialogs.EffWsMove, "session_id", "ses_1", "directory", ""))
	if got := (*hits)[1]; got != `PATCH /api/session/ses_1/directory {"directory":""}` {
		t.Fatalf("request %q", got)
	}
	rej, _ := wsCore(t, func(w http.ResponseWriter, _ *http.Request) { wsFail(w, 409, "not a worktree of the project") })
	out = rej.Run(context.Background(), store.NewEffect(dialogs.EffWsMove, "session_id", "ses_1", "directory", "/x"))
	if len(out) != 1 {
		t.Fatalf("a rejected move changes no session: %+v", out)
	}
	if tt, ok := out[0].(store.ToastShown); !ok || tt.Level != store.ToastError || !strings.Contains(tt.Text, "not a worktree of the project") {
		t.Fatalf("%+v", out[0])
	}
}

func TestDraftMovePostsTheWorktreeWithTheSessionThenSyncs(t *testing.T) {
	r, hits := wsCore(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"directory":"/w/feat","branch":"feat"}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"ses_1","directory":"/w/feat"}`))
	})
	out := r.Run(context.Background(), store.NewEffect(dialogs.EffWsDraftCreate, "session_id", "ses_1", "branch", "feat"))
	if got := (*hits)[0]; got != `POST /api/worktree {"branch":"feat","session_id":"ses_1"}` {
		t.Fatalf("request %q", got)
	}
	created, ok := out[0].(dialogs.WsDraftCreated)
	if !ok || created.Err != "" {
		t.Fatalf("%+v", out)
	}
	// The first step shows `Moving session…` and starts the sync.
	m := New(Options{})
	oc, handled := workspaceMessage(m, Env{}, created)
	if !handled || len(oc.Effects) != 1 || oc.Effects[0].Kind != dialogs.EffWsDraftSync {
		t.Fatalf("%+v", oc)
	}
	if DraftStage("ses_1") != dialogs.WsStageMoving {
		t.Fatalf("stage %q", DraftStage("ses_1"))
	}
	out = r.Run(context.Background(), oc.Effects[0])
	if len(out) != 3 {
		t.Fatalf("%+v", out)
	}
	workspaceMessage(m, Env{}, out[0])
	if DraftStage("ses_1") != "" {
		t.Fatalf("the progress ends: %q", DraftStage("ses_1"))
	}
	if tt := out[2].(store.ToastShown); tt.Text != "Session moved to /w/feat" {
		t.Fatalf("%q", tt.Text)
	}
}

func TestDraftMoveFailureShowsTheTitledErrorAndKeepsTheDraft(t *testing.T) {
	r, hits := wsCore(t, func(w http.ResponseWriter, _ *http.Request) { wsFail(w, 409, "branch exists") })
	out := r.Run(context.Background(), store.NewEffect(dialogs.EffWsDraftCreate, "session_id", "ses_2", "branch", "feat"))
	created := out[0].(dialogs.WsDraftCreated)
	if created.Err != "branch exists" {
		t.Fatalf("%+v", created)
	}
	setDraftStage("ses_2", dialogs.WsStageCreating)
	oc, _ := workspaceMessage(New(Options{}), Env{}, created)
	if DraftStage("ses_2") != "" {
		t.Fatal("the progress must end on failure")
	}
	if len(oc.Msgs) == 0 || len(oc.Effects) != 0 {
		t.Fatalf("%+v", oc)
	}
	if len(*hits) != 1 {
		t.Fatalf("only the POST goes out: %v", *hits)
	}
	ts, ok := oc.Msgs[0].(store.ToastShown)
	if !ok || ts.Level != store.ToastError || !strings.Contains(ts.Text, dialogs.WsDraftFailedTitle) || !strings.Contains(ts.Text, "branch exists") {
		t.Fatalf("%+v", oc.Msgs[0])
	}
}

func TestInheritLocationPatchesOnlyForInheritFromAWorktree(t *testing.T) {
	newModel := func(mode, dir string) *Model {
		p := prefs.Default()
		p.Ext[prefs.KeyNewSessionLocation] = mode
		st := store.State{Prefs: p,
			Route:    store.Route{Kind: store.RouteSession, SessionID: "cur"},
			Projects: []store.Project{{ID: "p1", Path: "/p"}},
			Sessions: map[string]*store.SessionState{"cur": {Meta: wire.SessionInfo{ID: "cur", ProjectID: "p1", Directory: dir}}}}
		m := New(Options{})
		m.st = st
		return m
	}
	created := func(id string) store.SessionCreated {
		return store.SessionCreated{Data: wire.SessionData{Session: wire.SessionInfo{ID: id, ProjectID: "p1"}}}
	}
	if _, ok := inheritLocation(newModel(prefs.NewLocationLaunch, "/w/a"), created("n1")); ok {
		t.Error("launch must not move")
	}
	if _, ok := inheritLocation(newModel(prefs.NewLocationInherit, ""), created("n2")); ok {
		t.Error("a session in the project folder must not move")
	}
	if _, ok := inheritLocation(newModel(prefs.NewLocationInherit, "/p/"), created("n3")); ok {
		t.Error("the project folder under another spelling must not move")
	}
	m := newModel(prefs.NewLocationInherit, "/w/a")
	oc, ok := inheritLocation(m, created("n4"))
	if !ok || len(oc.Effects) == 0 {
		t.Fatalf("%+v", oc)
	}
	last := oc.Effects[len(oc.Effects)-1]
	if last.Kind != EffWsInherit || last.Args["session_id"] != "n4" || last.Args["directory"] != "/w/a" {
		t.Fatalf("%+v", last)
	}
	if _, ok := inheritLocation(newModel(prefs.NewLocationInherit, "/w/a"), created("n4")); ok {
		t.Error("the echo of the same session must not repeat the PATCH")
	}
}

func TestWsInheritPatchesAndKeepsTheFolderWithAnInfoToastOnRefusal(t *testing.T) {
	r, hits := wsCore(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"id":"n1","directory":"/w/a"}`))
	})
	out := r.Run(context.Background(), store.NewEffect(EffWsInherit, "session_id", "n1", "directory", "/w/a"))
	if got := (*hits)[0]; got != `PATCH /api/session/n1/directory {"directory":"/w/a"}` {
		t.Fatalf("request %q", got)
	}
	if _, ok := out[0].(store.SessionUpdated); !ok || len(out) != 1 {
		t.Fatalf("%+v", out)
	}
	rej, _ := wsCore(t, func(w http.ResponseWriter, _ *http.Request) { wsFail(w, 409, "worktree is gone") })
	out = rej.Run(context.Background(), store.NewEffect(EffWsInherit, "session_id", "n1", "directory", "/w/a"))
	tt, ok := out[0].(store.ToastShown)
	if !ok || tt.Level != store.ToastInfo || !strings.Contains(tt.Text, "worktree is gone") {
		t.Fatalf("%+v", out)
	}
}

func TestWorkingDirectoryNeedsAnOpenSession(t *testing.T) {
	m := New(Options{})
	oc := openWorkspaceDialog(m, Env{State: store.State{Route: store.Route{Kind: store.RouteHome}}}, dialogs.KindWorkDirMenu)
	if len(oc.Msgs) != 1 {
		t.Fatalf("%+v", oc)
	}
	if _, ok := oc.Msgs[0].(store.ToastShown); !ok {
		t.Fatalf("%+v", oc.Msgs[0])
	}
}
