package app

import (
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/views/panels"
	"github.com/dhana0123/bellu-code/internal/tui/views/screens"
)

// A failed page or panel is recorded with the method, path and status of the
// request it names, not a placeholder (Requirements 21.114 and 21.137).
func TestFailuresRecordTheRealRequestLine(t *testing.T) {
	newSeams(t)
	r := newScrRig(t, true)
	r.h.Send(PageFailed{Page: "security", Section: "findings", Err: "boom", Request: "GET /api/experimental/findings 500"})
	r.h.Send(panels.Failed{Panel: "tasks", Err: "down", Request: "GET /api/session/s1/tasks no answer"})
	f := r.h.Model().scr.failures
	if len(f) != 2 {
		t.Fatalf("failures %+v", f)
	}
	if f[0].Method != "GET" || f[0].Path != "/api/experimental/findings" || f[0].Status != 500 {
		t.Fatalf("page failure %+v", f[0])
	}
	if f[1].Path != "/api/session/s1/tasks" || f[1].Status != 0 {
		t.Fatalf("panel failure %+v", f[1])
	}
}

func TestApplyRequestLineIgnoresMalformedLines(t *testing.T) {
	for _, line := range []string{"", "GET", "GET /x", "GET /x abc"} {
		f := screens.Failure{Method: "GET", Path: "(page)", Status: 7}
		applyRequestLine(&f, line)
		if f.Path != "(page)" || f.Status != 7 {
			t.Errorf("%q changed %+v", line, f)
		}
	}
}
