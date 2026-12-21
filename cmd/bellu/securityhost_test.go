package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/tool"
	"github.com/dhana0123/bellu-code/internal/findings"
	"github.com/dhana0123/bellu-code/internal/scanners/belluscan"
	"github.com/dhana0123/bellu-code/internal/store/sqlite"
	sqlitemigrations "github.com/dhana0123/bellu-code/migrations/sqlite"
)

type fakeSubmitter struct {
	dir  string
	opts belluscan.SubmitOptions
}

func (f *fakeSubmitter) SubmitWith(_ context.Context, dir string, o belluscan.SubmitOptions) (belluscan.Submission, error) {
	f.dir, f.opts = dir, o
	return belluscan.Submission{ScanID: "scan1", Root: dir}, nil
}

func secFixture(t *testing.T) (*securityHost, *findingsWiring, string, string) {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, t.TempDir(), "ws1", sqlite.Options{Migrations: sqlitemigrations.FS})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	st := findings.New(db)
	t.Cleanup(st.Close)
	proj := t.TempDir()
	asset, err := belluscan.TargetID(proj)
	if err != nil {
		t.Fatal(err)
	}
	mk := func(id, a string) findings.Finding {
		return findings.Finding{ID: id, RuleID: "r", Title: "t" + id, Category: "code_and_dependencies",
			Type: findings.TypeVulnerability, Severity: findings.SevHigh, AssetID: a, Source: "grype"}
	}
	if _, err := st.Report(ctx, findings.ScanRef{}, []findings.Finding{mk("mine", asset), mk("other", "asset-other")}); err != nil {
		t.Fatal(err)
	}
	h := newSecurityHost(proj, filepath.Join(t.TempDir(), "wt"))
	w := &findingsWiring{store: st}
	h.bind(w, nil)
	return h, w, proj, asset
}

func upd(h *securityHost, root, args string) (string, bool) {
	return h.Call(context.Background(), tool.SecurityCall{Kind: "findings", Op: "update", Root: root, SessionID: "s1", Args: json.RawMessage(args)})
}

func TestSecurityHostUpdate(t *testing.T) {
	h, w, proj, _ := secFixture(t)
	if text, bad := upd(h, proj, `{"id":"mine","status":"resolved"}`); !bad || !strings.Contains(text, "rescan") {
		t.Fatalf("resolved must be rejected: %q %v", text, bad)
	}
	if text, bad := upd(h, proj, `{"id":"other","status":"in_progress"}`); !bad || !strings.Contains(text, "another project") {
		t.Fatalf("other project: %q %v", text, bad)
	}
	if text, bad := upd(h, proj, `{"id":"mine","status":"in_progress"}`); bad {
		t.Fatalf("update: %q", text)
	}
	f, events, err := w.store.Get(context.Background(), "mine")
	if err != nil || f.Status != findings.StatusInProgress {
		t.Fatalf("status %v %v", f.Status, err)
	}
	last := events[len(events)-1]
	if last.Actor != "agent:s1" || !strings.Contains(last.Reason, "s1") {
		t.Fatalf("event %+v", last)
	}
	if text, bad := upd(h, proj, `{"id":"mine","status":"in_progress"}`); !bad {
		t.Fatalf("same status must fail: %q", text)
	}
	if text, bad := upd(h, proj, `{"id":"mine","status":"ignored"}`); !bad || !strings.Contains(text, "reason") {
		t.Fatalf("ignored needs a reason: %q %v", text, bad)
	}
	if text, bad := upd(h, proj, `{"id":"mine","status":"accepted_risk","reason":"user agreed"}`); bad {
		t.Fatalf("accepted_risk: %q", text)
	}
}

func TestSecurityHostWorktreeUsesProject(t *testing.T) {
	h, _, proj, _ := secFixture(t)
	wt := filepath.Join(h.worktreeBase, "feature")
	if got := h.projectRoot(wt); got != proj {
		t.Fatalf("worktree root %q, want %q", got, proj)
	}
	if text, bad := upd(h, wt, `{"id":"mine","status":"in_progress"}`); bad {
		t.Fatalf("worktree update: %q", text)
	}
}

func TestSecurityHostRescanTarget(t *testing.T) {
	h, _, proj, _ := secFixture(t)
	sub := &fakeSubmitter{}
	h.submit = sub
	text, bad := h.Call(context.Background(), tool.SecurityCall{Kind: "findings", Op: "rescan", Root: filepath.Join(h.worktreeBase, "wt1")})
	if bad || !strings.Contains(text, "scan1") || sub.dir != proj || sub.opts.Engines != nil {
		t.Fatalf("rescan %q %v dir=%q opts=%+v", text, bad, sub.dir, sub.opts)
	}
	h.submit = nil
	if text, bad := h.Call(context.Background(), tool.SecurityCall{Kind: "findings", Op: "rescan", Root: proj}); !bad || !strings.Contains(text, "not available") {
		t.Fatalf("no scanner: %q %v", text, bad)
	}
}

func TestSecurityHostNilWiringAndEngine(t *testing.T) {
	h := newSecurityHost(t.TempDir(), "")
	for _, k := range []string{"findings", "sbom", "graph"} {
		if h.Available(k) {
			t.Errorf("%s available without wiring", k)
		}
	}
	if text, bad := h.Call(context.Background(), tool.SecurityCall{Kind: "findings", Op: "list"}); !bad || !strings.Contains(text, "not enabled") {
		t.Fatalf("nil fnd: %q %v", text, bad)
	}
	if text, bad := h.Call(context.Background(), tool.SecurityCall{Kind: "graph", Op: "describe_schema"}); !bad || text != "the knowledge graph is not available" {
		t.Fatalf("nil engine: %q %v", text, bad)
	}
	if text, bad := h.Call(context.Background(), tool.SecurityCall{Kind: "graph", Op: "annotate_entity"}); !bad || !strings.Contains(text, "read operations only") {
		t.Fatalf("annotate must be refused: %q %v", text, bad)
	}
}

func TestPublishFindingUpdates(t *testing.T) {
	_, w, proj, asset := secFixture(t)
	_ = proj
	bus := event.New()
	sub := bus.Subscribe()
	defer sub.Close()
	ch := sub.C
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { publishFindingUpdates(ctx, w.store, bus, 20*time.Millisecond); close(done) }()
	time.Sleep(50 * time.Millisecond) // the subscription is set up in the goroutine
	h := newSecurityHost(proj, "")
	h.bind(w, nil)
	for _, s := range []string{"in_progress", "open"} {
		if text, bad := upd(h, proj, `{"id":"mine","status":"`+s+`"}`); bad {
			t.Fatal(text)
		}
	}
	select {
	case e := <-waitType(ch, event.TypeFindingUpdated):
		var d struct {
			IDs     []string `json:"ids"`
			AssetID string   `json:"asset_id"`
		}
		if err := json.Unmarshal(e.Data, &d); err != nil || len(d.IDs) != 1 || d.IDs[0] != "mine" || d.AssetID != asset {
			t.Fatalf("payload %s %v", e.Data, err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no finding.updated event")
	}
	cancel()
	<-done
}

func waitType(ch <-chan event.Event, typ string) <-chan event.Event {
	out := make(chan event.Event, 1)
	go func() {
		for e := range ch {
			if e.Type == typ {
				out <- e
				return
			}
		}
	}()
	return out
}
