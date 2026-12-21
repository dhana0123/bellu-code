package tool

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type fakeSecHost struct {
	avail map[string]bool
	got   SecurityCall
	text  string
	isErr bool
}

func (f *fakeSecHost) Available(k string) bool { return f.avail[k] }
func (f *fakeSecHost) Call(_ context.Context, r SecurityCall) (string, bool) {
	f.got = r
	return f.text, f.isErr
}

func TestSecurityOffered(t *testing.T) {
	if NewFindings(nil).Offered() {
		t.Fatal("offered without a host")
	}
	h := &fakeSecHost{avail: map[string]bool{"findings": true}}
	if !NewFindings(h).Offered() || NewSBOM(h).Offered() || NewGraph(h).Offered() {
		t.Fatal("offered flags must follow Available")
	}
}

func TestFindingsTarget(t *testing.T) {
	f := NewFindings(&fakeSecHost{})
	for op, want := range map[string]string{"list": "read", "get": "read", "update": "update", "rescan": "rescan"} {
		got, err := f.Target(json.RawMessage(`{"op":"` + op + `"}`))
		if err != nil || got.Kind != TargetName || got.Value != want {
			t.Errorf("%s: %+v %v", op, got, err)
		}
	}
	if got, _ := NewSBOM(nil).Target(json.RawMessage(`{}`)); got.Value != "sbom" {
		t.Errorf("sbom target %+v", got)
	}
	if got, _ := NewGraph(nil).Target(json.RawMessage(`{"op":"find_path"}`)); got.Value != "graph" {
		t.Errorf("graph target %+v", got)
	}
}

func TestSecurityRunPassesRootSessionAndArgs(t *testing.T) {
	dir := t.TempDir()
	p, err := NewPaths(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := &fakeSecHost{avail: map[string]bool{"findings": true, "graph": true, "sbom": true}, text: "ok"}
	var tl Tool = NewFindings(h)
	tl = tl.(Rooted).WithPaths(p)
	res, err := Invoke(context.Background(), tl, Call{SessionID: "s1", Input: json.RawMessage(`{"op":"update","id":"f1","status":"in_progress","reason":"r"}`)})
	if err != nil || res.IsError || res.Text != "ok" {
		t.Fatalf("%+v %v", res, err)
	}
	if h.got.Kind != "findings" || h.got.Op != "update" || h.got.SessionID != "s1" || h.got.Root != p.Root() {
		t.Fatalf("call %+v", h.got)
	}
	var args map[string]any
	if err := json.Unmarshal(h.got.Args, &args); err != nil || args["id"] != "f1" || args["status"] != "in_progress" || args["op"] != nil {
		t.Fatalf("args %s", h.got.Args)
	}
	// graph forwards only the args object; sbom defaults the op.
	if _, err := Invoke(context.Background(), NewGraph(h), Call{Input: json.RawMessage(`{"op":"find_entities","args":{"type":"host"}}`)}); err != nil {
		t.Fatal(err)
	}
	if h.got.Op != "find_entities" || string(h.got.Args) != `{"type":"host"}` {
		t.Fatalf("graph call %+v %s", h.got, h.got.Args)
	}
	if _, err := Invoke(context.Background(), NewSBOM(h), Call{Input: json.RawMessage(`{"op":"get","search":"lodash"}`)}); err != nil {
		t.Fatal(err)
	}
	if h.got.Op != "get" {
		t.Fatalf("sbom op %q", h.got.Op)
	}
}

func TestSecurityRunRedactsAndRejectsBadOp(t *testing.T) {
	h := &fakeSecHost{avail: map[string]bool{"findings": true}, text: "key ghp_abcdefghijklmnopqrstuvwxyz0123456789"}
	res, _ := Invoke(context.Background(), NewFindings(h), Call{Input: json.RawMessage(`{"op":"get","id":"x"}`)})
	if strings.Contains(res.Text, "ghp_abcdefghijklmnopqrstuvwxyz0123456789") {
		t.Fatalf("not redacted: %q", res.Text)
	}
	if res, _ := Invoke(context.Background(), NewFindings(h), Call{Input: json.RawMessage(`{"op":"delete"}`)}); !res.IsError {
		t.Fatal("unknown op must fail schema validation")
	}
}

func TestSecurityForcedCallWhenUnavailable(t *testing.T) {
	res, err := NewGraph(&fakeSecHost{}).Run(context.Background(), Call{Input: json.RawMessage(`{"op":"describe_schema"}`)})
	if err != nil || !res.IsError || res.Text != "the knowledge graph is not available" {
		t.Fatalf("%+v %v", res, err)
	}
	res, _ = NewFindings(nil).Run(context.Background(), Call{Input: json.RawMessage(`{"op":"list"}`)})
	if !res.IsError || !strings.Contains(res.Text, "not enabled") {
		t.Fatalf("%+v", res)
	}
}
