package main

import (
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"pgregory.net/rapid"
)

// fvOtherFlags draws a random set of flags that never include --session,
// --continue or --url.
func fvOtherFlags(rt *rapid.T) []string {
	val := rapid.SampledFrom([]string{"", " ", "abc", "hello world", "x=y"})
	var args []string
	if rapid.Bool().Draw(rt, "prompt") {
		args = append(args, rapid.SampledFrom([]string{"-p", "--prompt", "-prompt"}).Draw(rt, "pname"), val.Draw(rt, "pv"))
	}
	if rapid.Bool().Draw(rt, "model") {
		args = append(args, "--model", val.Draw(rt, "mv"))
	}
	if rapid.Bool().Draw(rt, "agent") {
		args = append(args, "--agent", val.Draw(rt, "av"))
	}
	if rapid.Bool().Draw(rt, "logs") {
		args = append(args, "--print-logs")
	}
	return args
}

// fvSessionArgs draws one spelling of --session with a value.
func fvSessionArgs(rt *rapid.T) []string {
	v := rapid.SampledFrom([]string{"", "x", "known", "ses_1", "a b"}).Draw(rt, "sv")
	switch rapid.IntRange(0, 4).Draw(rt, "sspell") {
	case 0:
		return []string{"--session", v}
	case 1:
		return []string{"-session", v}
	case 2:
		return []string{"-s", v}
	case 3:
		return []string{"--session=" + v}
	default:
		return []string{"-s=" + v}
	}
}

// fvContinueArgs draws one spelling of --continue that turns it on.
func fvContinueArgs(rt *rapid.T) []string {
	return []string{rapid.SampledFrom([]string{"--continue", "-continue", "-c", "--continue=true", "-c=true", "-c=1"}).Draw(rt, "cspell")}
}

// Feature: bellu-code-tui, Property 1: Launch flags are validated before any connection
// **Validates: Requirements 1.3, 1.12**
func TestPropFVSessionWithContinueFailsBeforeConnecting(t *testing.T) {
	srv := fakeCore(t, "")
	defer srv.Close()
	termtest.Check(t, func(rt *rapid.T) {
		h := newTUIHarness(t, srv.URL, "", rapid.Bool().Draw(rt, "tty"))
		groups := [][]string{fvSessionArgs(rt), fvContinueArgs(rt), fvOtherFlags(rt)}
		if rapid.Bool().Draw(rt, "withURL") {
			groups = append(groups, []string{"--url", rapid.SampledFrom([]string{srv.URL, "http://127.0.0.1:1"}).Draw(rt, "url")})
		}
		var args []string
		for _, g := range rapid.Permutation(groups).Draw(rt, "order") {
			args = append(args, g...)
		}
		code, _, errOut := runTUI(args...)
		if code != exitUsage {
			rt.Fatalf("args %q: exit code %d, want %d (stderr %q)", args, code, exitUsage, errOut)
		}
		if !strings.Contains(errOut, "--session") || !strings.Contains(errOut, "--continue") {
			rt.Fatalf("args %q: stderr does not name both options: %q", args, errOut)
		}
		if h.probes != 0 || h.launcher.started != 0 || h.launch != nil {
			rt.Fatalf("args %q: connection attempted: probes=%d started=%d launched=%v", args, h.probes, h.launcher.started, h.launch != nil)
		}
	})
}

// Feature: bellu-code-tui, Property 1: Launch flags are validated before any connection
// **Validates: Requirements 1.3, 1.12**
func TestPropFVURLNeverInvokesLauncher(t *testing.T) {
	srv := fakeCore(t, "")
	defer srv.Close()
	termtest.Check(t, func(rt *rapid.T) {
		h := newTUIHarness(t, "", "", true)
		url := rapid.SampledFrom([]string{srv.URL, "http://127.0.0.1:1"}).Draw(rt, "url")
		groups := [][]string{{"--url", url}, fvOtherFlags(rt)}
		if rapid.Bool().Draw(rt, "session") {
			groups = append(groups, fvSessionArgs(rt))
		}
		if rapid.Bool().Draw(rt, "continue") {
			groups = append(groups, fvContinueArgs(rt))
		}
		var args []string
		for _, g := range rapid.Permutation(groups).Draw(rt, "order") {
			args = append(args, g...)
		}
		runTUI(args...)
		if h.launcher.started != 0 {
			rt.Fatalf("args %q: launcher started %d times", args, h.launcher.started)
		}
	})
}
