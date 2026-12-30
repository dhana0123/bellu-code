package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/httpapi"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/provider/fake"
	"github.com/dhana0123/bellu-code/internal/core/question"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

// scriptedCore is a running Core that answers with a scripted provider.
type scriptedCore struct {
	URL string
	Dir string
}

// startScriptedCore starts the Core routes on a free loopback port. Tools are the
// built-in file tools and the question tool; reads are allowed by a
// global rule and everything else asks. The server stops with the test.
func startScriptedCore(t *testing.T, turns ...fake.Turn) scriptedCore {
	t.Helper()
	dir := t.TempDir()
	db, err := session.Open(context.Background(), filepath.Join(dir, "bellu.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`INSERT INTO project (id, root, name, time_created) VALUES ('prj_1',?,'p',1)`, dir); err != nil {
		t.Fatal(err)
	}
	bus := event.New()
	reg := provider.NewRegistry()
	if err := reg.Register(fake.New(turns...)); err != nil {
		t.Fatal(err)
	}
	opts := config.Options{Project: dir, Home: dir, Getenv: func(string) string { return "" }}
	res, err := config.Load(opts)
	if err != nil {
		t.Fatal(err)
	}
	snap := config.NewSnapshot(res)
	wt := config.NewWatcher(opts, snap, bus)
	pm := permission.New(bus, nil)
	pm.SetGlobal(config.Permissions{"read": {Action: config.ActionAllow}})
	qm := question.New(bus)
	paths, err := tool.NewPaths(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	box := agent.NewToolbox(pm, tool.Builtins(tool.Builtin{Paths: paths, Questions: qm})...)
	core := httpapi.NewCore(httpapi.Deps{
		Store: session.NewStore(db, bus), Bus: bus, Providers: reg, Config: snap,
		Permissions: pm, Questions: qm, Credentials: credential.Open(filepath.Join(dir, "cred")),
		Runner:    agent.Deps{Provider: httpapi.RouteProviders(reg), Tools: box},
		ProjectID: "prj_1", ProjectDir: dir, Home: dir, Version: "1.2.3", Reload: wt.Reload,
	})
	mux := http.NewServeMux()
	if err := core.MountCore(mux, nil); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return scriptedCore{URL: srv.URL, Dir: dir}
}
