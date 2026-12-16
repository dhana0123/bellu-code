package tool

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestFileToolsRejectInvalidArguments(t *testing.T) {
	_, p := ftSetup(t)
	cases := []struct {
		name string
		tl   Tool
		in   map[string]any
	}{
		{"read without path", NewRead(p), map[string]any{}},
		{"read with numeric path", NewRead(p), map[string]any{"path": 3}},
		{"write without content", NewWrite(p), map[string]any{"path": "a.txt"}},
		{"edit without newString", NewEdit(p), map[string]any{"path": "a.txt", "oldString": "x"}},
		{"patch without patchText", NewPatch(p), map[string]any{}},
		{"grep without pattern", NewGrep(p), map[string]any{}},
		{"glob without pattern", NewGlob(p), map[string]any{}},
		{"shell without command", NewShell(p), map[string]any{}},
		{"shell negative timeout", NewShell(p), map[string]any{"command": "true", "timeout": -1}},
		{"webfetch without url", NewWebFetch(), map[string]any{}},
		{"webfetch bad format", NewWebFetch(), map[string]any{"url": "http://x", "format": "pdf"}},
		{"webfetch zero timeout", NewWebFetch(), map[string]any{"url": "http://x", "timeout": 0}},
		{"webfetch timeout over max", NewWebFetch(), map[string]any{"url": "http://x", "timeout": 121}},
		{"todo bad status", NewTodo(NewTodoStore()), map[string]any{"todos": []map[string]any{{"content": "a", "status": "later"}}}},
		{"skill empty name", NewSkill(nil), map[string]any{"name": ""}},
		{"task without prompt", NewTask(nil), map[string]any{"agent": "explore"}},
	}
	for _, c := range cases {
		res := ftRun(t, c.tl, c.in)
		if !res.IsError || !strings.HasPrefix(res.Text, "invalid arguments for "+c.tl.Name()) {
			t.Errorf("%s: got %+v", c.name, res)
		}
	}
	res, err := Invoke(context.Background(), NewRead(p), Call{Input: json.RawMessage(`{not json`)})
	if err != nil || !res.IsError || !strings.Contains(res.Text, "not valid JSON") {
		t.Errorf("malformed JSON: %+v, %v", res, err)
	}
}

func TestWriteAndReadOutsideProjectAreFlagged(t *testing.T) {
	_, p := ftSetup(t)
	for _, tl := range []Tool{NewWrite(p), NewEdit(p), NewPatch(p)} {
		if tl.Name() == "patch" {
			continue // patch targets come from the patch text
		}
		tg, err := tl.Target(json.RawMessage(`{"path":"../escape.txt"}`))
		if err != nil || !tg.Outside {
			t.Errorf("%s target %+v %v", tl.Name(), tg, err)
		}
	}
}

func TestEditAndPatchMissingFile(t *testing.T) {
	root, p := ftSetup(t)
	res := ftRun(t, NewEdit(p), map[string]any{"path": "nope.txt", "oldString": "a", "newString": "b"})
	if !res.IsError {
		t.Fatalf("edit of missing file: %+v", res)
	}
	res = ftRun(t, NewPatch(p), map[string]any{"patchText": "*** Begin Patch\n*** Update File: nope.txt\n-a\n+b\n*** End Patch"})
	if !res.IsError {
		t.Fatalf("patch of missing file: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(root, "nope.txt")); err == nil {
		t.Fatal("missing file was created")
	}
}

func TestGrepIgnoreRulesNested(t *testing.T) {
	root, p := ftSetup(t)
	ftWrite(t, filepath.Join(root, "pkg/.gitignore"), "gen_*.go\n")
	ftWrite(t, filepath.Join(root, "pkg/gen_x.go"), "marker\n")
	ftWrite(t, filepath.Join(root, "pkg/keep.go"), "marker\n")
	ftWrite(t, filepath.Join(root, "other/gen_y.go"), "marker\n")
	res := ftRun(t, NewGrep(p), map[string]any{"pattern": "marker"})
	if res.IsError || strings.Contains(res.Text, "gen_x.go") {
		t.Fatalf("nested ignore not applied: %q", res.Text)
	}
	if !strings.Contains(res.Text, "keep.go") || !strings.Contains(res.Text, "gen_y.go") {
		t.Fatalf("expected matches missing: %q", res.Text)
	}
}

func shellTool(t *testing.T) *Shell {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell commands")
	}
	_, p := ftSetup(t)
	return NewShell(p)
}

func TestShellSuccessAndEnvironment(t *testing.T) {
	sh := shellTool(t)
	res := ftRun(t, sh, map[string]any{"command": "echo hi; echo \"$BELLU:$AGENT\" >&2"})
	if res.IsError || res.Text != "hi\n1:1" || res.Metadata["exit"] != 0 {
		t.Fatalf("got %+v", res)
	}
	root := sh.paths.Root()
	res = ftRun(t, sh, map[string]any{"command": "pwd"})
	if res.Text != root {
		t.Fatalf("pwd %q, want %q", res.Text, root)
	}
}

func TestShellWorkdir(t *testing.T) {
	sh := shellTool(t)
	ftWrite(t, filepath.Join(sh.paths.Root(), "sub/f"), "x")
	res := ftRun(t, sh, map[string]any{"command": "pwd", "workdir": "sub"})
	if res.IsError || filepath.Base(res.Text) != "sub" {
		t.Fatalf("workdir: %+v", res)
	}
	res = ftRun(t, sh, map[string]any{"command": "pwd", "workdir": "missing"})
	if !res.IsError || !strings.HasPrefix(res.Text, "Working directory does not exist") {
		t.Fatalf("missing workdir: %+v", res)
	}
	res = ftRun(t, sh, map[string]any{"command": "pwd", "workdir": "sub/f"})
	if !res.IsError || !strings.HasPrefix(res.Text, "Working directory is not a directory") {
		t.Fatalf("file workdir: %+v", res)
	}
}

func TestShellNonZeroExit(t *testing.T) {
	sh := shellTool(t)
	res := ftRun(t, sh, map[string]any{"command": "echo partial; exit 3"})
	if !res.IsError || res.Metadata["exit"] != 3 || res.Text != "partial\n\nExit code: 3" {
		t.Fatalf("got %+v", res)
	}
	res = ftRun(t, sh, map[string]any{"command": "exit 4"})
	if !res.IsError || res.Text != "Exit code: 4" {
		t.Fatalf("no output: %+v", res)
	}
	res = ftRun(t, sh, map[string]any{"command": "   "})
	if !res.IsError || res.Text != "command is empty" {
		t.Fatalf("blank: %+v", res)
	}
}

func TestShellTimeoutKillsProcess(t *testing.T) {
	sh := shellTool(t)
	start := time.Now()
	res := ftRun(t, sh, map[string]any{"command": "echo before; sleep 30", "timeout": 200})
	if !res.IsError || res.Metadata["timeout"] != true {
		t.Fatalf("got %+v", res)
	}
	if !strings.HasPrefix(res.Text, "before\n\nCommand timed out after 200ms") {
		t.Fatalf("text %q", res.Text)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("took %s", d)
	}
}

func TestShellKillsBackgroundChildOnTimeout(t *testing.T) {
	sh := shellTool(t)
	marker := filepath.Join(sh.paths.Root(), "late")
	cmd := "(sleep 2; touch " + marker + ") & sleep 30"
	res := ftRun(t, sh, map[string]any{"command": cmd, "timeout": 200})
	if !res.IsError {
		t.Fatalf("got %+v", res)
	}
	time.Sleep(2500 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("background child survived the timeout")
	}
}

func TestShellContextCancelReturnsError(t *testing.T) {
	sh := shellTool(t)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(200 * time.Millisecond); cancel() }()
	_, err := Invoke(ctx, sh, Call{Input: json.RawMessage(`{"command":"sleep 30"}`)})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestShellTruncatesLongOutput(t *testing.T) {
	sh := shellTool(t)
	res := ftRun(t, sh, map[string]any{"command": "head -c 120000 /dev/zero | tr '\\0' a; echo; echo END"})
	if res.IsError || res.Metadata["truncated"] != true {
		t.Fatalf("meta %+v", res.Metadata)
	}
	if !strings.HasPrefix(res.Text, "[output truncated") || !strings.HasSuffix(res.Text, "END") {
		t.Fatalf("head %q", res.Text[:40])
	}
	if len(res.Text) > shellMaxOutput+100 {
		t.Fatalf("len %d", len(res.Text))
	}
}

func TestShellTarget(t *testing.T) {
	_, p := ftSetup(t)
	tg, err := NewShell(p).Target(json.RawMessage(`{"command":"ls -la"}`))
	if err != nil || tg.Kind != TargetCommand || tg.Value != "ls -la" {
		t.Fatalf("%+v %v", tg, err)
	}
}

func fetch(t *testing.T, w *WebFetch, in map[string]any) Result {
	t.Helper()
	return ftRun(t, w, in)
}

func TestWebFetchFormats(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/page":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte("<html><head><title>T</title></head><body><h1>Title</h1><script>bad()</script><p>Hello <b>world</b></p></body></html>"))
		case "/data":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"a":1}`))
		}
	}))
	defer srv.Close()
	w := NewWebFetch()

	res := fetch(t, w, map[string]any{"url": srv.URL + "/page"})
	if res.IsError || !strings.Contains(res.Text, "# Title") || !strings.Contains(res.Text, "**world**") || strings.Contains(res.Text, "bad()") {
		t.Fatalf("markdown: %+v", res)
	}
	res = fetch(t, w, map[string]any{"url": srv.URL + "/page", "format": "text"})
	if res.IsError || !strings.Contains(res.Text, "Hello world") || strings.Contains(res.Text, "<") || strings.Contains(res.Text, "bad()") {
		t.Fatalf("text: %+v", res)
	}
	res = fetch(t, w, map[string]any{"url": srv.URL + "/page", "format": "html"})
	if !strings.Contains(res.Text, "<h1>Title</h1>") {
		t.Fatalf("html: %+v", res)
	}
	res = fetch(t, w, map[string]any{"url": srv.URL + "/data"})
	if res.Text != `{"a":1}` {
		t.Fatalf("json: %+v", res)
	}
}

func TestWebFetchErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/missing":
			http.NotFound(w, r)
		case "/image":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("png"))
		case "/binary":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write([]byte("bin"))
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		case "/slow":
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
		}
	}))
	defer srv.Close()
	w := NewWebFetch()
	cases := []struct {
		name string
		in   map[string]any
		want string
	}{
		{"status", map[string]any{"url": srv.URL + "/missing"}, "request failed with status code 404"},
		{"image", map[string]any{"url": srv.URL + "/image"}, "Unsupported fetched image content type: image/png"},
		{"binary", map[string]any{"url": srv.URL + "/binary"}, "Unsupported fetched file content type"},
		{"redirect loop", map[string]any{"url": srv.URL + "/loop"}, "Too many redirects"},
		{"timeout", map[string]any{"url": srv.URL + "/slow", "timeout": 0.2}, "Request timed out"},
		{"scheme", map[string]any{"url": "ftp://example.com/x"}, "URL must use http:// or https://"},
		{"credentials", map[string]any{"url": "http://user:pw@example.com/"}, "URL must not include credentials"},
	}
	for _, c := range cases {
		res := fetch(t, w, c.in)
		if !res.IsError || !strings.HasPrefix(res.Text, "Unable to fetch ") || !strings.Contains(res.Text, c.want) {
			t.Errorf("%s: %+v", c.name, res)
		}
	}
}

func TestWebFetchNetworkError(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close() // nothing listens on this address any more
	res := fetch(t, NewWebFetch(), map[string]any{"url": url + "/x", "timeout": 5})
	if !res.IsError || !strings.HasPrefix(res.Text, "Unable to fetch "+url) {
		t.Fatalf("got %+v", res)
	}
}

func TestWebFetchRedirectChecksEveryHop(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/final", http.StatusMovedPermanently)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("done"))
	}))
	defer srv.Close()
	var seen []string
	w := NewWebFetch()
	w.CheckURL = func(_ context.Context, u string) error { seen = append(seen, u); return nil }
	res := fetch(t, w, map[string]any{"url": srv.URL + "/start#frag"})
	if res.IsError || res.Text != "done" || len(seen) != 1 || seen[0] != srv.URL+"/final" {
		t.Fatalf("res %+v seen %v", res, seen)
	}
	w.CheckURL = func(context.Context, string) error { return errors.New("denied by rule") }
	res = fetch(t, w, map[string]any{"url": srv.URL + "/start"})
	if !res.IsError || !strings.Contains(res.Text, "denied by rule") {
		t.Fatalf("blocked hop: %+v", res)
	}
}

func TestWebFetchTargetStripsFragment(t *testing.T) {
	tg, err := NewWebFetch().Target(json.RawMessage(`{"url":"https://example.com/a?b=1#top"}`))
	if err != nil || tg.Kind != TargetURL || tg.Value != "https://example.com/a?b=1" {
		t.Fatalf("%+v %v", tg, err)
	}
}

func TestTodoTool(t *testing.T) {
	store := NewTodoStore()
	td := NewTodo(store)
	run := func(session string, todos []TodoItem) Result {
		b, _ := json.Marshal(map[string]any{"todos": todos})
		res, err := Invoke(context.Background(), td, Call{SessionID: session, Input: b})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	res := run("s1", []TodoItem{{"a", "completed"}, {"b", "in_progress"}, {"c", "pending"}, {"d", "cancelled"}})
	want := `Todos updated: 1/4 completed, 1 in progress, 1 pending, 1 cancelled. In progress: "b"`
	if res.IsError || res.Text != want {
		t.Fatalf("got %q", res.Text)
	}
	run("s2", []TodoItem{{"other", "pending"}})
	if got := store.Get("s1"); len(got) != 4 {
		t.Fatalf("s1 list %v", got)
	}
	if got := store.Get("s2"); len(got) != 1 || got[0].Content != "other" {
		t.Fatalf("s2 list %v", got)
	}
	// A new call replaces the list; an empty list clears it.
	run("s1", []TodoItem{{"only", "pending"}})
	if got := store.Get("s1"); len(got) != 1 {
		t.Fatalf("replace %v", got)
	}
	res = run("s1", []TodoItem{})
	if res.Text != "Todos cleared" || len(store.Get("s1")) != 0 {
		t.Fatalf("clear: %q %v", res.Text, store.Get("s1"))
	}
	if tg, _ := td.Target(nil); tg != (Target{}) {
		t.Fatalf("target %+v", tg)
	}
}

type fakeSkills map[string]SkillBody

func (f fakeSkills) Skill(name string) (SkillBody, bool) { b, ok := f[name]; return b, ok }

func TestSkillTool(t *testing.T) {
	sk := NewSkill(fakeSkills{"deploy": {Name: "deploy", Directory: "/skills/deploy", Body: "\nStep one.\n"}})
	res := ftRun(t, sk, map[string]any{"name": " deploy "})
	want := "<skill name=\"deploy\" directory=\"/skills/deploy\">\nStep one.\n</skill>"
	if res.IsError || res.Text != want {
		t.Fatalf("got %+v", res)
	}
	res = ftRun(t, sk, map[string]any{"name": "nope"})
	if !res.IsError || !strings.HasPrefix(res.Text, "Unable to load skill nope") {
		t.Fatalf("unknown: %+v", res)
	}
	res = ftRun(t, NewSkill(nil), map[string]any{"name": "deploy"})
	if !res.IsError {
		t.Fatalf("nil source: %+v", res)
	}
}

type fakeRunner struct {
	req SubagentRequest
	res SubagentResult
	err error
}

func (f *fakeRunner) Subagents() []SubagentInfo {
	return []SubagentInfo{{Name: "explore", Description: "reads code"}, {Name: "review"}}
}

func (f *fakeRunner) RunSubagent(_ context.Context, req SubagentRequest) (SubagentResult, error) {
	f.req = req
	return f.res, f.err
}

func TestTaskTool(t *testing.T) {
	r := &fakeRunner{res: SubagentResult{SessionID: "child", Text: "found it"}}
	tk := NewTask(r)
	if d := tk.Description(); !strings.Contains(d, "- explore: reads code") || !strings.Contains(d, "- review\n") {
		t.Fatalf("description %q", d)
	}
	b, _ := json.Marshal(map[string]any{"agent": "explore", "description": "look", "prompt": "find x"})
	res, err := Invoke(context.Background(), tk, Call{SessionID: "parent", Input: b})
	if err != nil || res.IsError || res.Text != "found it" || res.Metadata["session_id"] != "child" {
		t.Fatalf("%+v %v", res, err)
	}
	if r.req.ParentSessionID != "parent" || r.req.Agent != "explore" || r.req.Prompt != "find x" {
		t.Fatalf("request %+v", r.req)
	}
	tg, _ := tk.Target(b)
	if tg.Kind != TargetName || tg.Value != "explore" {
		t.Fatalf("target %+v", tg)
	}

	res = ftRun(t, tk, map[string]any{"agent": "ghost", "prompt": "p"})
	if !res.IsError || !strings.Contains(res.Text, `Unknown subagent "ghost". Available: explore, review`) {
		t.Fatalf("unknown: %+v", res)
	}
	r.res.Text = "  "
	res = ftRun(t, tk, map[string]any{"agent": "explore", "prompt": "p"})
	if res.IsError || res.Text != "(the subagent returned no text)" {
		t.Fatalf("empty: %+v", res)
	}
	r.err = errors.New("boom")
	res = ftRun(t, tk, map[string]any{"agent": "explore", "prompt": "p"})
	if !res.IsError || res.Text != "subagent explore failed: boom" {
		t.Fatalf("failure: %+v", res)
	}
	res = ftRun(t, NewTask(nil), map[string]any{"agent": "explore", "prompt": "p"})
	if !res.IsError || res.Text != "subagents are not available" {
		t.Fatalf("nil runner: %+v", res)
	}
}

func TestTaskToolCancelledContext(t *testing.T) {
	r := &fakeRunner{err: context.Canceled}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Invoke(ctx, NewTask(r), Call{Input: json.RawMessage(`{"agent":"explore","prompt":"p"}`)})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestBuiltinsMatchNames(t *testing.T) {
	_, p := ftSetup(t)
	tools := Builtins(Builtin{Paths: p})
	if len(tools) != len(BuiltinNames) {
		t.Fatalf("%d tools, %d names", len(tools), len(BuiltinNames))
	}
	for i, tl := range tools {
		if tl.Name() != BuiltinNames[i] {
			t.Errorf("tool %d is %s, want %s", i, tl.Name(), BuiltinNames[i])
		}
		if tl.Description() == "" || tl.InputSchema() == nil {
			t.Errorf("%s lacks description or schema", tl.Name())
		}
		if err := ValidateInput(tl, json.RawMessage(`{}`)); err == nil && tl.Name() != "list" {
			// Every tool except list has at least one required field.
			t.Errorf("%s accepts empty input", tl.Name())
		}
	}
}
