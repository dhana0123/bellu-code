//go:build unix

package format

import (
	"bytes"
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/config"
)

// script writes an executable shell script into dir and returns its path.
func script(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func readLog(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

type fixture struct {
	root, bin, log string
	logs           *bytes.Buffer
}

func newFixture(t *testing.T) fixture {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	return fixture{root: root, bin: bin, log: filepath.Join(bin, "calls.log"), logs: &bytes.Buffer{}}
}

func (fx fixture) runner(list ...Formatter) *Runner {
	return &Runner{
		Root:    fx.root,
		List:    func() []Formatter { return list },
		Timeout: 300 * time.Millisecond,
		Env:     func() []string { return []string{"PATH=/usr/bin:/bin", "SERVER_VAR=server"} },
		Logger:  log.New(fx.logs, "", 0),
	}
}

func TestFormatRunsArgvInRootWithEnv(t *testing.T) {
	fx := newFixture(t)
	exe := script(t, fx.bin, "fmt", `printf '%s|%s|%s|%s|%s\n' "$1" "$2" "$PWD" "$SERVER_VAR" "$ENTRY_VAR" >> `+fx.log+"\n")
	f := Formatter{Name: "fmt", Command: []string{exe, "--write", FileToken}, Extensions: []string{".go"},
		Environment: map[string]string{"ENTRY_VAR": "entry", "SERVER_VAR": "override"}}
	file := filepath.Join(fx.root, "a b.go") // a space must not split the argument
	if !fx.runner(f).Format(context.Background(), "a b.go") {
		t.Fatalf("format failed: %s", fx.logs)
	}
	want := "--write|" + file + "|" + fx.root + "|override|entry\n"
	if got := readLog(t, fx.log); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestFormatFirstSuccessStopsAndFailureFallsThrough(t *testing.T) {
	fx := newFixture(t)
	mk := func(name string, code int) Formatter {
		exe := script(t, fx.bin, name, "echo "+name+" >> "+fx.log+"\necho oops-"+name+" >&2\nexit "+string(rune('0'+code))+"\n")
		return Formatter{Name: name, Command: []string{exe, FileToken}, Extensions: []string{".ts"}}
	}
	r := fx.runner(mk("one", 1), mk("two", 0), mk("three", 0))
	if !r.Format(context.Background(), "x.ts") {
		t.Fatal("expected success")
	}
	if got := readLog(t, fx.log); got != "one\ntwo\n" {
		t.Fatalf("runs = %q", got)
	}
	if !strings.Contains(fx.logs.String(), "one") || !strings.Contains(fx.logs.String(), "oops-one") {
		t.Fatalf("failure not logged: %q", fx.logs)
	}
	if strings.Contains(fx.logs.String(), "two") {
		t.Fatalf("success logged as failure: %q", fx.logs)
	}

	// All failing: every match runs, the result is false.
	fx = newFixture(t)
	r = fx.runner(mk("a", 1), mk("b", 2))
	if r.Format(context.Background(), "x.ts") {
		t.Fatal("expected failure")
	}
	if got := readLog(t, fx.log); got != "a\nb\n" {
		t.Fatalf("runs = %q", got)
	}
}

func TestFormatMatchesSuffixOnly(t *testing.T) {
	fx := newFixture(t)
	exe := script(t, fx.bin, "fmt", "echo $1 >> "+fx.log+"\n")
	r := fx.runner(Formatter{Name: "erb", Command: []string{exe, FileToken}, Extensions: []string{".html.erb", ".C"}})
	for _, name := range []string{"a.go", "a.html", "a.c", "erb"} {
		if r.Format(context.Background(), name) {
			t.Fatalf("%s matched", name)
		}
	}
	if got := readLog(t, fx.log); got != "" {
		t.Fatalf("unmatched file formatted: %q", got)
	}
	if !r.Format(context.Background(), "view.html.erb") || !r.Format(context.Background(), "x.C") {
		t.Fatal("matching file not formatted")
	}
}

func TestFormatTimeoutKillsProcessGroup(t *testing.T) {
	fx := newFixture(t)
	survived := filepath.Join(fx.bin, "survived")
	// The child outlives the formatter unless the whole group is killed.
	exe := script(t, fx.bin, "slow", "(sleep 1; touch "+survived+") &\nsleep 30\n")
	r := fx.runner(Formatter{Name: "slow", Command: []string{exe}, Extensions: []string{".go"}})
	start := time.Now()
	if r.Format(context.Background(), "a.go") {
		t.Fatal("timed-out formatter reported success")
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("format took %v", d)
	}
	if !strings.Contains(fx.logs.String(), "timed out") {
		t.Fatalf("timeout not logged: %q", fx.logs)
	}
	time.Sleep(1500 * time.Millisecond)
	if _, err := os.Stat(survived); err == nil {
		t.Fatal("child of the formatter was not killed")
	}
}

func TestFormatMissingCommandIsLogged(t *testing.T) {
	fx := newFixture(t)
	r := fx.runner(Formatter{Name: "gone", Command: []string{filepath.Join(fx.bin, "nope"), FileToken}, Extensions: []string{".go"}})
	if r.Format(context.Background(), "a.go") {
		t.Fatal("missing formatter reported success")
	}
	if !strings.Contains(fx.logs.String(), "gone") {
		t.Fatalf("not logged: %q", fx.logs)
	}
}

func TestSourceOffByDefaultAndCached(t *testing.T) {
	fx := newFixture(t)
	exe := script(t, fx.bin, "fmt", "true\n")
	detects := 0
	builtin := Formatter{Name: "b", Extensions: []string{".go"}, Detect: func(string) []string {
		detects++
		return []string{exe, FileToken}
	}}
	var setting *config.Formatters
	src := Source(fx.root, func() *config.Formatters { return setting }, []Formatter{builtin}, time.Hour)

	if got := src(); got != nil {
		t.Fatalf("unset setting gave %v", got)
	}
	setting = &config.Formatters{Enabled: false}
	if got := src(); got != nil {
		t.Fatalf("false setting gave %v", got)
	}
	if detects != 0 {
		t.Fatalf("detection ran while off: %d", detects)
	}
	// A nil List (formatting off) runs nothing.
	if (&Runner{Root: fx.root}).Format(context.Background(), "a.go") {
		t.Fatal("runner without list formatted")
	}

	setting = &config.Formatters{Enabled: true}
	for range 3 {
		if got := src(); len(got) != 1 || got[0].Command[0] != exe {
			t.Fatalf("list = %+v", got)
		}
	}
	if detects != 1 {
		t.Fatalf("detects = %d, want 1 (cached)", detects)
	}
	// A changed setting detects again.
	setting = &config.Formatters{Enabled: true, Entries: []config.FormatterEntry{{Name: "extra", Command: []string{exe}, Extensions: []string{".md"}}}}
	if got := src(); len(got) != 2 {
		t.Fatalf("list = %+v", got)
	}
	if detects != 2 {
		t.Fatalf("detects = %d, want 2", detects)
	}
}
