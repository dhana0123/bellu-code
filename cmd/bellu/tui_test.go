package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/store"
)

type fakeLauncher struct {
	started, stopped int
	addr             string
	err              error
}

func (f *fakeLauncher) Start(context.Context) (string, func(), error) {
	f.started++
	if f.err != nil {
		return "", nil, f.err
	}
	return f.addr, func() { f.stopped++ }, nil
}

// fakeCore answers the routes the launch sequence reads.
func fakeCore(t *testing.T, password string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/info", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"version":"t"}`)) })
	mux.HandleFunc("/api/config", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{}`)) })
	mux.HandleFunc("/api/session/known", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"known","title":"t"}`))
	})
	mux.HandleFunc("/api/session/missing", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"code":"not_found","message":"no such session"}}`))
	})
	mux.HandleFunc("/api/session", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"old","time_updated":1},{"id":"new","time_updated":9},{"id":"kid","parent_id":"new","time_updated":99}]}`))
	})
	mux.HandleFunc("/api/model", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"provider_id":"p","model_id":"m"}]}`))
	})
	mux.HandleFunc("/api/agent", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"name":"build"},{"name":"secret","hidden":true}]}`))
	})
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if password != "" {
			if _, pw, ok := r.BasicAuth(); !ok || pw != password {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
		}
		mux.ServeHTTP(w, r)
	}))
}

// tuiHarness installs fakes and returns what the run phase received.
type tuiHarness struct {
	launcher *fakeLauncher
	launch   *tuiLaunch
	probes   int
}

func newTUIHarness(t *testing.T, base, password string, tty bool) *tuiHarness {
	t.Helper()
	isolate(t)
	h := &tuiHarness{launcher: &fakeLauncher{}}
	oldTUI, oldProbe := tui, serverProbe
	t.Cleanup(func() { tui, serverProbe = oldTUI, oldProbe })
	serverProbe = func(_ cliEnv, url string) (string, string, error) {
		h.probes++
		if url != "" {
			return url, password, nil
		}
		return base, password, nil
	}
	tui = tuiRuntime{
		launcher: h.launcher,
		timeout:  400 * time.Millisecond,
		ttys:     func() (bool, bool) { return tty, tty },
		run:      func(_ context.Context, l tuiLaunch) int { h.launch = &l; return exitOK },
	}
	return h
}

func runTUI(args ...string) (int, string, string) {
	var o, e bytes.Buffer
	code := runCLI(append([]string{"tui"}, args...), cliEnv{stdout: &o, stderr: &e, getenv: func(string) string { return "" }})
	return code, o.String(), e.String()
}

func TestTUISessionWithContinueIsRejectedBeforeConnecting(t *testing.T) {
	h := newTUIHarness(t, "", "", true)
	code, _, errOut := runTUI("--session", "x", "--continue", "--url", "http://127.0.0.1:1")
	if code != exitUsage || !strings.Contains(errOut, "--session") || !strings.Contains(errOut, "--continue") {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	if h.probes != 0 || h.launcher.started != 0 || h.launch != nil {
		t.Fatalf("connected: probes=%d started=%d", h.probes, h.launcher.started)
	}
}

func TestTUINonTerminalPrintsMessageWithoutControlSequences(t *testing.T) {
	h := newTUIHarness(t, "", "", false)
	code, out, errOut := runTUI()
	if code != exitFailure || out != "" || !strings.Contains(errOut, "interactive terminal") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	if strings.Contains(out+errOut, "\x1b") || h.probes != 0 {
		t.Fatalf("control sequence or connection: %q probes=%d", errOut, h.probes)
	}
}

func TestTUIHelpUsesBelluNaming(t *testing.T) {
	newTUIHarness(t, "", "", false)
	code, out, _ := runTUI("--help")
	if code != exitOK || !strings.Contains(out, "--continue") || !strings.Contains(out, "Bellu") {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

func TestTUIURLNeverStartsEmbeddedCore(t *testing.T) {
	h := newTUIHarness(t, "", "", true)
	code, _, errOut := runTUI("--url", "http://127.0.0.1:1")
	if code != exitFailure || !strings.Contains(errOut, "http://127.0.0.1:1") {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	if h.launcher.started != 0 {
		t.Fatal("launcher started with --url")
	}
}

func TestTUIReachableCoreIsUsedWithoutLauncher(t *testing.T) {
	srv := fakeCore(t, "")
	defer srv.Close()
	h := newTUIHarness(t, srv.URL, "", true)
	if code, _, errOut := runTUI("--prompt", "hello"); code != exitOK {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	if h.launcher.started != 0 || h.launch == nil || h.launch.Prompt != "hello" {
		t.Fatalf("launcher=%d launch=%+v", h.launcher.started, h.launch)
	}
}

func TestTUIEmbeddedCoreStartsWhenUnreachableAndStopsAfterRun(t *testing.T) {
	srv := fakeCore(t, "")
	defer srv.Close()
	h := newTUIHarness(t, "", "", true)
	h.launcher.addr = strings.TrimPrefix(srv.URL, "http://")
	if code, _, errOut := runTUI(); code != exitOK {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	if h.launcher.started != 1 || h.launcher.stopped != 1 {
		t.Fatalf("started=%d stopped=%d", h.launcher.started, h.launcher.stopped)
	}
}

func TestTUIEmbeddedCoreStoppedWhenLaunchLookupFails(t *testing.T) {
	srv := fakeCore(t, "")
	defer srv.Close()
	h := newTUIHarness(t, "", "", true)
	h.launcher.addr = strings.TrimPrefix(srv.URL, "http://")
	code, _, errOut := runTUI("--session", "missing")
	if code != exitFailure || !strings.Contains(errOut, `"missing"`) {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	if h.launcher.stopped != 1 || h.launch != nil {
		t.Fatalf("stopped=%d launch=%v", h.launcher.stopped, h.launch)
	}
}

func TestTUILauncherFailureExitsOne(t *testing.T) {
	h := newTUIHarness(t, "", "", true)
	h.launcher.err = errors.New("boom")
	code, _, errOut := runTUI()
	if code != exitFailure || !strings.Contains(errOut, "boom") {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
}

func TestTUIAuthenticationFailureDoesNotPrintCredential(t *testing.T) {
	srv := fakeCore(t, "right-secret")
	defer srv.Close()
	newTUIHarness(t, srv.URL, "wrong-secret", true)
	code, out, errOut := runTUI()
	if code != exitFailure || !strings.Contains(errOut, "authentication failed") {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	if strings.Contains(out+errOut, "wrong-secret") || strings.Contains(out+errOut, "right-secret") {
		t.Fatal("credential printed")
	}
}

func TestTUIBasicCredentialAccepted(t *testing.T) {
	srv := fakeCore(t, "right-secret")
	defer srv.Close()
	h := newTUIHarness(t, srv.URL, "right-secret", true)
	if code, _, errOut := runTUI(); code != exitOK || h.launch == nil {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
}

func TestTUIContinueOpensLatestTopLevelSession(t *testing.T) {
	srv := fakeCore(t, "")
	defer srv.Close()
	h := newTUIHarness(t, srv.URL, "", true)
	if code, _, errOut := runTUI("--continue"); code != exitOK {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	var nav *store.Navigate
	for _, m := range h.launch.Start {
		if n, ok := m.(store.Navigate); ok {
			nav = &n
		}
	}
	if nav == nil || nav.Route.Kind != store.RouteSession || nav.Route.SessionID != "new" {
		t.Fatalf("route=%+v", nav)
	}
}

func TestTUIUnknownModelAndAgentGiveNoticesAndKeepSelection(t *testing.T) {
	srv := fakeCore(t, "")
	defer srv.Close()
	h := newTUIHarness(t, srv.URL, "", true)
	if code, _, errOut := runTUI("--model", "p/nope", "--agent", "secret"); code != exitOK {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	var text []string
	for _, m := range h.launch.Start {
		if ts, ok := m.(store.ToastShown); ok {
			text = append(text, ts.Text)
		}
	}
	all := strings.Join(text, "|")
	if !strings.Contains(all, "p/nope") || !strings.Contains(all, "secret") {
		t.Fatalf("notices=%q", all)
	}
	var st store.State
	h.launch.Init(&st)
	if st.Selection.Model.ModelID != "" || st.ActiveAgent != "" {
		t.Fatalf("selection changed: %+v %q", st.Selection, st.ActiveAgent)
	}
}

func TestTUIKnownModelAndAgentAreSelected(t *testing.T) {
	srv := fakeCore(t, "")
	defer srv.Close()
	h := newTUIHarness(t, srv.URL, "", true)
	if code, _, errOut := runTUI("--model", "p/m", "--agent", "build"); code != exitOK {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	var st store.State
	h.launch.Init(&st)
	if st.Selection.Model.ProviderID != "p" || st.Selection.Model.ModelID != "m" || st.ActiveAgent != "build" {
		t.Fatalf("selection=%+v agent=%q", st.Selection, st.ActiveAgent)
	}
}

func TestTUIShortAliasesEqualLongFlags(t *testing.T) {
	long, _, err1 := parseTUIFlags([]string{"--session", "s1", "--prompt", "hi"})
	short, _, err2 := parseTUIFlags([]string{"-s", "s1", "-p", "hi"})
	if err1 != nil || err2 != nil || long != short {
		t.Fatalf("long=%+v short=%+v errs=%v %v", long, short, err1, err2)
	}
	c, _, err := parseTUIFlags([]string{"-c"})
	if err != nil || !c.Continue {
		t.Fatalf("%+v %v", c, err)
	}
	if _, _, err := parseTUIFlags([]string{"-s", "x", "-c"}); err == nil {
		t.Fatal("-s with -c accepted")
	}
	if _, _, err := parseTUIFlags([]string{"-s", " "}); err == nil {
		t.Fatal("blank -s accepted")
	}
}

func TestTUIPositionalDirectoryValidatedBeforeConnecting(t *testing.T) {
	h := newTUIHarness(t, "", "", true)
	missing := filepath.Join(t.TempDir(), "nope")
	code, _, errOut := runTUI(missing)
	if code != exitUsage || !strings.Contains(errOut, missing) {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	file := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	code, _, errOut = runTUI(file)
	if code != exitUsage || !strings.Contains(errOut, file) || !strings.Contains(errOut, "not a directory") {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	if h.probes != 0 || h.launcher.started != 0 {
		t.Fatalf("connected: probes=%d", h.probes)
	}
}

func TestTUIPositionalDirectoryIsParsedAfterFlags(t *testing.T) {
	dir := t.TempDir()
	f, _, err := parseTUIFlags([]string{"-c", dir, "--print-logs"})
	if err != nil || !f.Continue || !f.PrintLogs || f.Dir == "" {
		t.Fatalf("%+v %v", f, err)
	}
	if _, _, err := parseTUIFlags([]string{dir, dir}); err == nil {
		t.Fatal("two positionals accepted")
	}
}

func TestLogHoldHoldsUntilRelease(t *testing.T) {
	var out bytes.Buffer
	h := &logHold{w: &out}
	_, _ = h.Write([]byte("a\n"))
	h.Hold()
	_, _ = h.Write([]byte("b\n"))
	if out.String() != "a\n" {
		t.Fatalf("held output leaked: %q", out.String())
	}
	h.Release()
	_, _ = h.Write([]byte("c\n"))
	if out.String() != "a\nb\nc\n" {
		t.Fatalf("got %q", out.String())
	}
}

func TestExitLines(t *testing.T) {
	if got := exitLines("ses_1", false, "2.0.0", "1.0.0"); got != nil {
		t.Fatalf("non-terminal printed %v", got)
	}
	if got := exitLines("", true, "1.0.0", "1.0.0"); got != nil {
		t.Fatalf("no session printed %v", got)
	}
	got := exitLines("ses_1", true, "1.2.0", "1.1.9")
	if len(got) != 2 || got[1] != "Resume this session with: bellu tui --session ses_1" || !strings.Contains(got[0], "1.2.0") {
		t.Fatalf("%v", got)
	}
	if got := exitLines("s", true, "dev", "1.0.0"); len(got) != 1 {
		t.Fatalf("%v", got)
	}
}
