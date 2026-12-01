package scans

import (
	"context"
	"testing"

	"github.com/bellu/bellucode/services/bellud/internal/scanners/belluscan"
)

type fakeProjects struct {
	res   belluscan.Submission
	err   error
	got   string
	force bool
}

func (f *fakeProjects) Submit(_ context.Context, dir string, force bool) (belluscan.Submission, error) {
	f.got, f.force = dir, force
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
