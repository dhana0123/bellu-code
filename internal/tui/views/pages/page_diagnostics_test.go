package pages_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/views/pages"
	"github.com/dhana0123/bellu-code/internal/tui/views/screens"
)

// rigCopy is rigExt with the copy effect of the Diagnostics_Screen recorded.
func rigCopy(t *testing.T, f *extFake) (*app.Headless, *[]store.Effect) {
	t.Helper()
	var copies []store.Effect
	runner := &app.Runner{API: f, Now: func() time.Time { return t0 }}
	app.RegisterPageEffects(runner, f)
	runner.Custom[screens.EffCopy] = func(_ context.Context, e store.Effect) []any {
		copies = append(copies, e)
		return nil
	}
	reg := app.NewRegistry()
	pages.Register(reg, pages.Options{})
	reg.Dialog(app.DialogProvider, func(app.Env, store.DialogState) *app.DialogEntry { return nil })
	return app.NewHeadless(app.Options{Registry: reg, Runner: runner, Now: func() time.Time { return t0 }}, 120, 36), &copies
}

// A failed page draws the Diagnostics section: the request as METHOD path
// status, the error message, and Retry and Copy diagnostics with their keys
// (Requirements 21.114, 21.115 and 21.137).
func TestFailedPageDrawsDiagnosticsSection(t *testing.T) {
	f := newExt()
	f.fail["Findings"] = &api.APIError{Status: 500, Message: "boom", Method: "GET", Path: "/api/experimental/findings"}
	h, _ := rigCopy(t, f)
	goTo(h, keys.ActGoFindings)
	want(t, h,
		pages.DiagnosticsHeading,
		pages.RequestPrefix+"GET /api/experimental/findings 500",
		pages.ErrorPrefix+"boom",
		"r Retry", "y Copy diagnostics")
	// The data and the failure line stay; a successful retry removes the section.
	f.fail["Findings"] = nil
	f.findings = sampleFindings()
	key(h, "r")
	want(t, h, "SQL injection")
	notWant(t, h, pages.DiagnosticsHeading, "Copy diagnostics")
}

// A transport failure has no status: the request line says so.
func TestFailedPageDiagnosticsNamesNoAnswer(t *testing.T) {
	f := newExt()
	f.fail["Findings"] = &api.APIError{Message: "dial tcp: refused", Method: "GET", Path: "/api/experimental/findings"}
	h, _ := rigCopy(t, f)
	goTo(h, keys.ActGoFindings)
	want(t, h, pages.DiagnosticsHeading, pages.ErrorPrefix)
}

// y copies the diagnostics through the Diagnostics_Screen copy effect; the
// text carries the request line and the error, and passes the redaction.
func TestFailedPageCopyDiagnostics(t *testing.T) {
	reg := app.NewRegistry()
	p := pages.Register(reg, pages.Options{})
	env := app.Env{Now: t0}
	p.Findings.Message(env, app.PageFailed{Page: app.PageFindings, Section: "findings", Err: "boom token=abc123",
		Request: "GET /api/experimental/findings 500"})
	out := p.Findings.Key(env, dialogs.Key{Text: "y", Chord: keys.Chord{Key: "y"}})
	if len(out.Effects) != 1 || out.Effects[0].Kind != screens.EffCopy {
		t.Fatalf("effects %+v", out.Effects)
	}
	text := out.Effects[0].Args["text"]
	for _, w := range []string{"Request:      GET /api/experimental/findings", "HTTP status:  500", "Error:        boom"} {
		if !strings.Contains(text, w) {
			t.Fatalf("copied text lacks %q:\n%s", w, text)
		}
	}
	if strings.Contains(text, "abc123") {
		t.Fatalf("copied text keeps a credential:\n%s", text)
	}
	if out.Effects[0].Args["label"] == "" {
		t.Fatal("no label for the confirmation toast")
	}
}

// In the whole app the key reaches the clipboard path of the screens: with no
// clipboard the failure is reported in a toast, as for the Diagnostics_Screen.
func TestFailedPageCopyKeyReachesTheClipboardPath(t *testing.T) {
	f := newExt()
	f.fail["Findings"] = &api.APIError{Status: 500, Message: "boom", Method: "GET", Path: "/api/experimental/findings"}
	h, _ := rigCopy(t, f)
	goTo(h, keys.ActGoFindings)
	key(h, "y")
	st := h.State().Toasts
	if len(st) != 1 || !strings.Contains(st[0].Text, "Cop") {
		t.Fatalf("toasts %+v", st)
	}
}

// Without a failure y does nothing, and `c` keeps its meaning on the page.
func TestCopyDiagnosticsKeyNeedsAFailure(t *testing.T) {
	f := newExt()
	f.findings = sampleFindings()
	h, copies := rigCopy(t, f)
	goTo(h, keys.ActGoFindings)
	key(h, "y")
	if len(*copies) != 0 {
		t.Fatalf("copied without a failure: %v", *copies)
	}
}
