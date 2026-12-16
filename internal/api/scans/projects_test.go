package scans

import (
	"context"
	"reflect"
	"testing"

	"github.com/dhana0123/bellu-code/internal/scanners/belluscan"
)

type fakeProjects struct {
	res   belluscan.Submission
	err   error
	got   string
	force bool
	opts  belluscan.SubmitOptions
}

func (f *fakeProjects) SubmitWith(_ context.Context, dir string, o belluscan.SubmitOptions) (belluscan.Submission, error) {
	f.got, f.force, f.opts = dir, o.Force, o
	return f.res, f.err
}

func TestProjectEndpoint(t *testing.T) {
	cases := []struct {
		name string
		body string
		res  belluscan.Submission
		err  error
		code int
		key  string
	}{
		{"accepted", `{"directory":"/p","force":true}`, belluscan.Submission{ScanID: "ps_1", Root: "/p"}, nil, 202, "scanId"},
		{"skipped", `{"directory":"/p"}`, belluscan.Submission{Skipped: true}, nil, 200, "skipped"},
		{"missing directory", `{"force":true}`, belluscan.Submission{}, nil, 400, ""},
		{"bad json", `nope`, belluscan.Submission{}, nil, 400, ""},
		{"invalid dir", `{"directory":"rel"}`, belluscan.Submission{}, &belluscan.InvalidDirectoryError{Msg: "directory must be an absolute path"}, 400, ""},
		{"unavailable", `{"directory":"/p"}`, belluscan.Submission{}, belluscan.ErrUnavailable, 409, ""},
		{"invalid option", `{"directory":"/p","mode":"nope"}`, belluscan.Submission{}, &belluscan.InvalidOptionError{Field: "mode", Msg: "must be one of full, incremental, diff, staged"}, 400, ""},
		{"queue full", `{"directory":"/p"}`, belluscan.Submission{}, belluscan.ErrQueueFull, 409, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fp := &fakeProjects{res: c.res, err: c.err}
			h := newHandlerWith(t, true, fp)
			code, out := do(h, "POST", "/projects", c.body)
			if code != c.code {
				t.Fatalf("code = %d %v, want %d", code, out, c.code)
			}
			if c.key != "" && out[c.key] == nil {
				t.Fatalf("body %v lacks %s", out, c.key)
			}
		})
	}
	fp := &fakeProjects{res: belluscan.Submission{ScanID: "ps_1", Root: "/p"}}
	do(newHandlerWith(t, true, fp), "POST", "/projects", `{"directory":"/p","force":true}`)
	if fp.got != "/p" || !fp.force {
		t.Fatalf("submit got %q force %v", fp.got, fp.force)
	}
}

func TestProjectEndpointFlagOffAndNotWired(t *testing.T) {
	if code, _ := do(newHandlerWith(t, false, &fakeProjects{}), "POST", "/projects", `{"directory":"/p"}`); code != 404 {
		t.Fatalf("flag off = %d, want 404 (Req 33.17)", code)
	}
	code, out := do(newHandlerWith(t, true, nil), "POST", "/projects", `{"directory":"/p"}`)
	if code != 409 || out["code"] != "scanner_unavailable" {
		t.Fatalf("not wired = %d %v", code, out)
	}
}

func TestProjectEndpointPassesScanOptions(t *testing.T) {
	f := &fakeProjects{res: belluscan.Submission{ScanID: "ps_1", Root: "/p"}}
	body := `{"directory":"/p","mode":"diff","ref":"origin/main","baseline":"/b/base.json"}`
	if code, out := do(newHandlerWith(t, true, f), "POST", "/projects", body); code != 202 {
		t.Fatalf("status %d: %v", code, out)
	}
	want := belluscan.SubmitOptions{Mode: "diff", Ref: "origin/main", Baseline: "/b/base.json"}
	if !reflect.DeepEqual(f.opts, want) {
		t.Fatalf("options %+v, want %+v", f.opts, want)
	}
}

func TestProjectEndpointPassesEngines(t *testing.T) {
	f := &fakeProjects{res: belluscan.Submission{ScanID: "ps_1", Root: "/p"}}
	body := `{"directory":"/p","force":true,"engines":["secrets","code"]}`
	if code, out := do(newHandlerWith(t, true, f), "POST", "/projects", body); code != 202 {
		t.Fatalf("status %d: %v", code, out)
	}
	if want := []string{"secrets", "code"}; !reflect.DeepEqual(f.opts.Engines, want) {
		t.Fatalf("engines %v, want %v", f.opts.Engines, want)
	}
	// Omitted engines stay nil: every enabled engine runs, as before.
	f = &fakeProjects{res: belluscan.Submission{ScanID: "ps_2", Root: "/p"}}
	do(newHandlerWith(t, true, f), "POST", "/projects", `{"directory":"/p","force":true}`)
	if f.opts.Engines != nil {
		t.Fatalf("engines %v, want nil when omitted", f.opts.Engines)
	}
	// A rejected engine list is a 400 on the engines field.
	f = &fakeProjects{err: &belluscan.InvalidOptionError{Field: "engines", Msg: `engine "x" is not enabled`}}
	code, out := do(newHandlerWith(t, true, f), "POST", "/projects", `{"directory":"/p","engines":["x"]}`)
	if code != 400 {
		t.Fatalf("bad engine = %d %v, want 400", code, out)
	}
}
