//go:build !windows

package term

// Task 23.36: OpenPath (Requirements 22.61 and 22.62) against a real process.
// The opener is a script on a PATH of its own, so the test runs the real
// exec.LookPath and exec.CommandContext, which openpath_test.go replaces with
// fakes.

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeOpener installs a script named like the opener of the platform on a
// PATH that holds nothing else. The script writes its arguments, one per line,
// to the returned file and exits with status.
func fakeOpener(t *testing.T, status int) (argsFile string) {
	t.Helper()
	bin := t.TempDir()
	argsFile = filepath.Join(t.TempDir(), "args")
	script := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\" >> '" + argsFile + "'; done\nexit " + string(rune('0'+status)) + "\n"
	if err := os.WriteFile(filepath.Join(bin, OpenerName(runtime.GOOS)), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	return argsFile
}

func TestOpenPathRunsTheOpenerOnPathWithThePathAsTheOnlyArgument(t *testing.T) {
	args := fakeOpener(t, 0)
	env := OpenEnv{GOOS: runtime.GOOS}
	if !OpenerFound(env) {
		t.Fatal("the fake opener is not found on PATH")
	}
	// A path with a space, a quote and shell syntax reaches the opener whole:
	// no shell sees it.
	dir := filepath.Join(t.TempDir(), "a b", "$(touch pwned);'q'")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := OpenPath(env, dir); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(args)
	if err != nil {
		t.Fatalf("the opener did not run: %v", err)
	}
	if got := strings.TrimRight(string(raw), "\n"); got != dir {
		t.Fatalf("opener arguments %q, want the path %q alone", got, dir)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "pwned")); err == nil {
		t.Fatal("the path was run by a shell")
	}
}

func TestOpenPathWithoutAnOpenerOnPath(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // an empty directory
	env := OpenEnv{GOOS: runtime.GOOS}
	if OpenerFound(env) {
		t.Fatal("an opener was found on an empty PATH")
	}
	if err := OpenPath(env, t.TempDir()); !errors.Is(err, ErrNoOpener) {
		t.Fatalf("error %v, want ErrNoOpener", err)
	}
}

func TestOpenPathReportsAFailingOpener(t *testing.T) {
	args := fakeOpener(t, 3)
	err := OpenPath(OpenEnv{GOOS: runtime.GOOS}, t.TempDir())
	if err == nil || errors.Is(err, ErrNoOpener) {
		t.Fatalf("error %v, want the exit error of the opener", err)
	}
	if _, statErr := os.Stat(args); statErr != nil {
		t.Fatal("the failing opener did not run")
	}
}
