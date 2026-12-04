package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// repo creates a git work tree with the given tracked files and returns its root.
func repo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for p, c := range files {
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return dir
}

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "names.txt")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestMatchIsCaseInsensitiveAndReportsPathAndLine(t *testing.T) {
	root := repo(t, map[string]string{
		"a/one.txt": "fine\nsome Zork-Name here\n",
		"two.txt":   "ZORKNAME\nclean\nzork name\n",
		"clean.txt": "nothing\n",
	})
	cfg := writeConfig(t, "# comment\n\nzork-name\nZorkName\nzork name\n")
	got, err := check(root, cfg)
	if err != nil {
		t.Fatal(err)
	}
	var s []string
	for _, m := range got {
		s = append(s, m.String())
	}
	want := "a/one.txt:2,two.txt:1,two.txt:3"
	if strings.Join(s, ",") != want {
		t.Fatalf("matches = %v, want %s", s, want)
	}
}

func TestNoMatch(t *testing.T) {
	root := repo(t, map[string]string{"a.txt": "hello\n"})
	got, err := check(root, writeConfig(t, "zork\n"))
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestConfigFileInsideRepoIsNotScanned(t *testing.T) {
	root := repo(t, map[string]string{"names.txt": "zork\n", "a.txt": "ok\n"})
	got, err := check(root, filepath.Join(root, "names.txt"))
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestBadConfiguration(t *testing.T) {
	root := repo(t, map[string]string{"a.txt": "zork\n"})
	for name, cfg := range map[string]string{
		"missing":  filepath.Join(t.TempDir(), "nope.txt"),
		"empty":    writeConfig(t, ""),
		"comments": writeConfig(t, "# only\n\n  \n"),
		"dir":      t.TempDir(),
	} {
		if _, err := check(root, cfg); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}

// TestCLIExitCodesAndNoLineContent runs the command and checks exit codes and
// that the matched line is not printed.
func TestCLIExitCodesAndNoLineContent(t *testing.T) {
	root := repo(t, map[string]string{"a.txt": "ok\nsecret-zork-line\n"})
	run := func(cfg string) (string, int) {
		out, err := exec.Command("go", "run", ".", "-root", root, "-config", cfg).CombinedOutput()
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return string(out), ee.ExitCode()
		}
		if err != nil {
			t.Fatal(err)
		}
		return string(out), 0
	}
	out, code := run(writeConfig(t, "zork\n"))
	if code != 1 || !strings.Contains(out, "a.txt:2") || strings.Contains(out, "secret") {
		t.Fatalf("match: code=%d out=%q", code, out)
	}
	if _, code := run(writeConfig(t, "absent\n")); code != 0 {
		t.Fatalf("no match: code=%d", code)
	}
	if _, code := run(filepath.Join(t.TempDir(), "missing")); code == 0 {
		t.Fatal("missing config: want non-zero")
	}
}
