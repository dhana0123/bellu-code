package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// writeFakeBun writes a shell script standing in for bun. It records its argv and cwd,
// echoes the key to stderr (to prove redaction), and prints a result line.
func writeFakeBun(t *testing.T, dir, body string) string {
	t.Helper()
	p := filepath.Join(dir, "bun")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestOracleRunPassesArgsAndRedacts(t *testing.T) {
	dir := t.TempDir()
	ref := filepath.Join(dir, "ref")
	if err := os.Mkdir(ref, 0o755); err != nil {
		t.Fatal(err)
	}
	argsFile := filepath.Join(dir, "args")
	bun := writeFakeBun(t, dir, `
printf '%s\n' "$@" > "`+argsFile+`"
pwd >> "`+argsFile+`"
echo "auth failed for $FAKE_PROVIDER_KEY" >&2
echo 'log line'
echo '{"events":[{"type":"text","part":{"text":"hi"}},{"type":"step_finish"}],"text":"hi","exitCode":0,"stderr":"key=sk-test-secret-123"}'
`)
	o := Oracle{Ref: ref, Bun: bun, Script: "/x/run.ts"}
	out, err := o.Run(context.Background(), OracleInput{
		ProviderID: "openai", ModelID: "gpt-5.4", Prompt: "say hi",
		BaseURL: "http://127.0.0.1:1/oracle/v1", Workdir: dir, KeyEnv: "FAKE_PROVIDER_KEY",
		Env: map[string]string{"FAKE_PROVIDER_KEY": "sk-test-secret-123"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Events) != 2 || out.Text != "hi" || out.ExitCode != 0 {
		t.Fatalf("unexpected output %+v", out)
	}
	if strings.Contains(out.Stderr, "sk-test-secret-123") || !strings.Contains(out.Stderr, "[REDACTED]") {
		t.Fatalf("stderr not redacted: %q", out.Stderr)
	}
	raw, _ := os.ReadFile(argsFile)
	got := string(raw)
	for _, want := range []string{"/x/run.ts", "--provider\nopenai", "--model\ngpt-5.4",
		"--base-url\nhttp://127.0.0.1:1/oracle/v1", "--key-env\nFAKE_PROVIDER_KEY", "--prompt\nsay hi",
		"--workdir\n" + dir, "--ref\n" + ref, "liveparity-oracle-home-", "\n" + ref + "\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("args/cwd missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "sk-test-secret-123") {
		t.Fatal("key value appeared on the command line")
	}
}

func TestOracleRunReportsScriptFailure(t *testing.T) {
	dir := t.TempDir()
	bun := writeFakeBun(t, dir, `echo "boom $FAKE_PROVIDER_KEY" >&2; exit 3`)
	_, err := Oracle{Ref: dir, Bun: bun, Script: "/x/run.ts"}.Run(context.Background(), OracleInput{
		ProviderID: "openai", ModelID: "m", Prompt: "p", BaseURL: "http://x", Workdir: dir,
		KeyEnv: "FAKE_PROVIDER_KEY", Env: map[string]string{"FAKE_PROVIDER_KEY": "sk-test-secret-123"},
	})
	if err == nil || !strings.Contains(err.Error(), "exited 3") {
		t.Fatalf("want exit error, got %v", err)
	}
	if strings.Contains(err.Error(), "sk-test-secret-123") {
		t.Fatal("key value in error")
	}
}

func TestOracleRunRequiresFields(t *testing.T) {
	if _, err := (Oracle{}).Run(context.Background(), OracleInput{}); err == nil {
		t.Fatal("want error for empty input")
	}
}

// TestOracleAgainstFakeServer runs the real oracle (OpenCode from source) against a local
// fake OpenAI endpoint and checks that its requests reach the overridden base URL.
// Opt-in: LIVEPARITY_ORACLE_E2E=1 (needs bun, /home/ubuntu/opencode-ref, and network
// for the models catalog).
func TestOracleAgainstFakeServer(t *testing.T) {
	if os.Getenv("LIVEPARITY_ORACLE_E2E") != "1" {
		t.Skip("set LIVEPARITY_ORACLE_E2E=1")
	}
	var mu sync.Mutex
	var paths []string
	var sawKey bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.Method+" "+r.URL.Path)
		sawKey = sawKey || r.Header.Get("Authorization") == "Bearer sk-fake-oracle-0001"
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"fake"}}`))
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	out, err := Oracle{}.Run(ctx, OracleInput{
		ProviderID: "openai", ModelID: "gpt-5.4", Prompt: "hi",
		BaseURL: srv.URL + "/v1", Workdir: t.TempDir(), KeyEnv: "FAKE_ORACLE_KEY",
		Env: map[string]string{"FAKE_ORACLE_KEY": "sk-fake-oracle-0001"},
	})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	t.Logf("requests: %v; events: %d", paths, len(out.Events))
	if len(paths) == 0 || paths[0] != "POST /v1/responses" {
		t.Fatalf("no request reached the fake base URL: %v", paths)
	}
	if !sawKey {
		t.Fatal("key from env was not sent")
	}
	for _, e := range out.Events {
		if strings.Contains(string(e), "sk-fake-oracle-0001") {
			t.Fatal("key value in events")
		}
	}
}
