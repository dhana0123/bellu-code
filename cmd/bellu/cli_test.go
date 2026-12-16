package main

import (
	"bytes"
	"errors"
	"net"
	"strconv"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/legacyvalues"
)

func runCLIFor(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var o, e bytes.Buffer
	code := runCLI(args, cliEnv{stdout: &o, stderr: &e, getenv: func(string) string { return "" }})
	return code, o.String(), e.String()
}

// isolate points HOME and the working directory at empty folders.
func isolate(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Chdir(t.TempDir())
}

func TestCLIUnknownCommandExitsTwoWithHelpOnStderr(t *testing.T) {
	code, out, errOut := runCLIFor(t, "frobnicate")
	if code != exitUsage || out != "" {
		t.Fatalf("code=%d stdout=%q", code, out)
	}
	if !strings.Contains(errOut, `unknown command "frobnicate"`) || !strings.Contains(errOut, helpText()) {
		t.Fatalf("stderr=%q", errOut)
	}
}

func TestCLIMissingCommandExitsTwo(t *testing.T) {
	code, out, errOut := runCLIFor(t)
	if code != exitUsage || out != "" || !strings.Contains(errOut, "missing command") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
}

func TestCLIBadFlagExitsTwoWithHelpOnStderr(t *testing.T) {
	isolate(t)
	for _, args := range [][]string{
		{"serve", "--bogus"},
		{"serve", "extra"},
		{"serve", "--port", "70000"},
		{"serve", "--hostname", " "},
		{"open", "--bogus"},
		{"open", "--port", "-5"},
		{"version", "extra"},
		{"cve", "bogus"},
	} {
		code, out, errOut := runCLIFor(t, args...)
		if code != exitUsage || out != "" {
			t.Errorf("%v: code=%d stdout=%q", args, code, out)
		}
		if !strings.HasPrefix(errOut, "error:") || !strings.Contains(errOut, helpText()) {
			t.Errorf("%v: stderr=%q", args, errOut)
		}
	}
}

func TestCLIServePortInUseExitsOne(t *testing.T) {
	isolate(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	code, out, errOut := runCLIFor(t, "serve", "--hostname", "127.0.0.1", "--port", port)
	if code != exitFailure || strings.Contains(out, "Bellu Code: http") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	if !strings.Contains(errOut, "cannot bind") || !strings.Contains(errOut, port) {
		t.Fatalf("stderr=%q", errOut)
	}
	if strings.Contains(errOut, helpText()) {
		t.Fatalf("runtime failure must not print help: %q", errOut)
	}
}

func TestCLIOpenBrowserFailureExitsOne(t *testing.T) {
	isolate(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	old := openBrowser
	defer func() { openBrowser = old }()
	var opened string
	openBrowser = func(url string) error { opened = url; return errors.New("no browser") }
	code, out, errOut := runCLIFor(t, "open", "--hostname", "127.0.0.1", "--port", port)
	if code != exitFailure || out != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	want := "http://127.0.0.1:" + port + "/"
	if opened != want || !strings.Contains(errOut, "cannot open the browser for "+want) || !strings.Contains(errOut, "no browser") {
		t.Fatalf("opened=%q stderr=%q", opened, errOut)
	}
}

func TestCLIOpenServerNotReachableExitsOne(t *testing.T) {
	isolate(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	ln.Close()
	old := openBrowser
	defer func() { openBrowser = old }()
	openBrowser = func(string) error { t.Error("browser must not open"); return nil }
	code, out, errOut := runCLIFor(t, "open", "--hostname", "127.0.0.1", "--port", port)
	if code != exitFailure || out != "" || !strings.Contains(errOut, "not reachable") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
}

func TestCLIOpenPrintsURLOnSuccess(t *testing.T) {
	isolate(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	old := openBrowser
	defer func() { openBrowser = old }()
	openBrowser = func(string) error { return nil }
	code, out, _ := runCLIFor(t, "open", "--hostname", "127.0.0.1", "--port", port)
	if code != exitOK || out != "Bellu Code: http://127.0.0.1:"+port+"/\n" {
		t.Fatalf("code=%d stdout=%q", code, out)
	}
}

func TestBrowserCommandPerPlatform(t *testing.T) {
	for goos, want := range map[string]string{"linux": "xdg-open", "darwin": "open", "windows": "rundll32"} {
		prog, args := browserCommand(goos, "http://x/")
		if prog != want || args[len(args)-1] != "http://x/" {
			t.Errorf("%s: %s %v", goos, prog, args)
		}
	}
}

func TestCLIHelpListsEveryCommand(t *testing.T) {
	for _, arg := range []string{"help", "--help", "-h"} {
		code, out, errOut := runCLIFor(t, arg)
		if code != exitOK || errOut != "" {
			t.Fatalf("%s: code=%d stderr=%q", arg, code, errOut)
		}
		for _, c := range commands {
			if !strings.Contains(out, "\n  "+c.name) {
				t.Errorf("%s: help lacks command %q", arg, c.name)
			}
		}
		for _, want := range []string{"code-graph build", "update check", "update install", "cve update", "security scan", "version", "help"} {
			if !strings.Contains(out, want) {
				t.Errorf("%s: help lacks %q", arg, want)
			}
		}
	}
}

func TestCLIHelpHasOneLinePerCommand(t *testing.T) {
	lines := strings.Split(strings.TrimRight(helpText(), "\n"), "\n")
	var cmdLines int
	for _, l := range lines {
		if strings.HasPrefix(l, "  ") {
			cmdLines++
		}
	}
	if cmdLines != len(helpLines) {
		t.Fatalf("%d command lines, %d help entries", cmdLines, len(helpLines))
	}
}

func TestCLIVersionPrintsVersion(t *testing.T) {
	old := version
	defer func() { version = old }()
	version = "1.2.3"
	code, out, errOut := runCLIFor(t, "version")
	if code != exitOK || out != "1.2.3\n" || errOut != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
}

func TestCLIOutputHasNoForbiddenIdentifier(t *testing.T) {
	forbidden := []string{"open" + "code", legacyvalues.LegacyCodeGraphName, "bellu" + "d "}
	var all []string
	_, help, _ := runCLIFor(t, "help")
	_, ver, _ := runCLIFor(t, "version")
	_, _, usage := runCLIFor(t, "nope")
	all = append(all, help, ver, usage)
	for _, text := range all {
		low := strings.ToLower(text)
		for _, f := range forbidden {
			if strings.Contains(low, f) {
				t.Errorf("output contains %q:\n%s", f, text)
			}
		}
	}
}
