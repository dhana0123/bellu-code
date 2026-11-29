//go:build unix

package codescan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bellu/bellucode/services/bellud/internal/scanners"
)

func fakeBin(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "foxguard")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func testRunner(path string) *Runner {
	r := NewRunner(Options{FoxguardPath: path, FoxguardTimeout: 5 * time.Second, MaxSARIFBytes: 1 << 20, EnvAllowlist: []string{"TZ"}})
	r.getenv = func(string) (string, bool) { return "", false }
	return r
}

func asRunErr(t *testing.T, err error) *RunError {
	t.Helper()
	var re *RunError
	if !errors.As(err, &re) {
		t.Fatalf("want *RunError, got %v", err)
	}
	return re
}

func TestRunSuccessExit0And1(t *testing.T) {
	for _, code := range []string{"0", "1"} {
		bin := fakeBin(t, `if [ "$1" = "--version" ]; then echo "foxguard 9.9.9"; exit 0; fi
echo '{"version":"2.1.0","runs":[]}'; exit `+code)
		res, err := testRunner(bin).Run(context.Background(), t.TempDir())
		if err != nil {
			t.Fatalf("exit %s: %v", code, err)
		}
		if !strings.Contains(string(res.SARIF), "2.1.0") || res.Version != "foxguard 9.9.9" {
			t.Fatalf("got %q version %q", res.SARIF, res.Version)
		}
	}
}

func TestRunArgvAndCwd(t *testing.T) {
	repo := t.TempDir()
	bin := fakeBin(t, `if [ "$1" = "--version" ]; then exit 0; fi
echo "$# $2 $3 $(pwd)"`)
	res, err := testRunner(bin).Run(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(repo)
	if got := strings.TrimSpace(string(res.SARIF)); got != "3 --format sarif "+real {
		t.Fatalf("got %q", got)
	}
}

func TestRunExitFailureCapturesStderr(t *testing.T) {
	bin := fakeBin(t, `if [ "$1" = "--version" ]; then exit 0; fi
echo boom >&2; exit 2`)
	_, err := testRunner(bin).Run(context.Background(), t.TempDir())
	re := asRunErr(t, err)
	if re.Category != CategoryExitFailure || re.Reason != scanners.ReasonScannerError || !strings.Contains(re.Msg, "boom") {
		t.Fatalf("%+v", re)
	}
}

func TestRunSignalIsFailure(t *testing.T) {
	bin := fakeBin(t, `if [ "$1" = "--version" ]; then exit 0; fi
kill -9 $$`)
	_, err := testRunner(bin).Run(context.Background(), t.TempDir())
	if re := asRunErr(t, err); re.Category != CategorySignal {
		t.Fatalf("%+v", re)
	}
}

func TestRunRejectsDashPath(t *testing.T) {
	_, err := testRunner(fakeBin(t, "exit 0")).Run(context.Background(), "-rf")
	if re := asRunErr(t, err); re.Reason != scanners.ReasonUnsafeInput {
		t.Fatalf("%+v", re)
	}
}

func TestRunTimeoutKillsGroup(t *testing.T) {
	bin := fakeBin(t, `if [ "$1" = "--version" ]; then exit 0; fi
sleep 30 & echo partial; wait`)
	r := testRunner(bin)
	r.opts.FoxguardTimeout = 300 * time.Millisecond
	start := time.Now()
	res, err := r.Run(context.Background(), t.TempDir())
	re := asRunErr(t, err)
	if re.Reason != scanners.ReasonTimeout || res.SARIF != nil || time.Since(start) > 5*time.Second {
		t.Fatalf("%+v res=%v after %s", re, res, time.Since(start))
	}
}

func TestRunCancel(t *testing.T) {
	bin := fakeBin(t, `if [ "$1" = "--version" ]; then exit 0; fi
sleep 30`)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(200 * time.Millisecond); cancel() }()
	start := time.Now()
	_, err := testRunner(bin).Run(ctx, t.TempDir())
	if !errors.Is(err, context.Canceled) || time.Since(start) > 5*time.Second {
		t.Fatalf("err=%v after %s", err, time.Since(start))
	}
}

func TestRunOutputLimit(t *testing.T) {
	bin := fakeBin(t, `if [ "$1" = "--version" ]; then exit 0; fi
yes x`)
	r := testRunner(bin)
	r.opts.MaxSARIFBytes = 1024
	res, err := r.Run(context.Background(), t.TempDir())
	if re := asRunErr(t, err); re.Category != CategoryOutputLimit || res.SARIF != nil {
		t.Fatalf("%+v", re)
	}
}

func TestLocateOverrideInvalidIsTerminal(t *testing.T) {
	good := fakeBin(t, "exit 0")
	r := testRunner(filepath.Join(t.TempDir(), "missing"))
	r.lookPath = func(string) (string, error) { return good, nil }
	_, err := r.Locate()
	re := asRunErr(t, err)
	if re.Category != CategoryOverrideInvalid || !strings.Contains(re.Msg, "missing") {
		t.Fatalf("%+v", re)
	}
}

func TestLocateEnvOverrideAndMiss(t *testing.T) {
	good := fakeBin(t, "exit 0")
	r := testRunner("")
	r.getenv = func(k string) (string, bool) {
		if k == foxguardPathEnv {
			return good, true
		}
		return "", false
	}
	if p, err := r.Locate(); err != nil || p != good {
		t.Fatalf("%q %v", p, err)
	}

	r = testRunner("")
	r.executable = func() (string, error) { return filepath.Join(t.TempDir(), "bellud"), nil }
	r.lookPath = func(string) (string, error) { return "", errors.New("nope") }
	_, err := r.Locate()
	re := asRunErr(t, err)
	if re.Category != CategoryNotFound || re.Reason != scanners.ReasonScannerError {
		t.Fatalf("%+v", re)
	}
	for _, want := range []string{"code_scan.foxguard_path", foxguardPathEnv, "executable directory", "PATH"} {
		if !strings.Contains(re.Msg, want) {
			t.Fatalf("missing %q in %q", want, re.Msg)
		}
	}
}

func TestEnvAllowListOnly(t *testing.T) {
	r := testRunner("")
	r.opts.EnvAllowlist = []string{"TZ", "AWS_SECRET_ACCESS_KEY", "HTTP_PROXY"}
	r.getenv = func(string) (string, bool) { return "v", true }
	env := r.environ()
	if len(env) != 1 || env[0] != "TZ=v" {
		t.Fatalf("%v", env)
	}
}
