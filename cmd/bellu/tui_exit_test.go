package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/term"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/views/panels"
)

func TestExitVersionLine(t *testing.T) {
	ok := func(v string) installedVersionReader { return func() (string, error) { return v, nil } }
	for _, c := range []struct {
		name string
		tty  bool
		own  string
		read installedVersionReader
		want []string
	}{
		{"newer", true, "1.2.0", ok("1.3.0\n"), []string{"Version 1.3.0 was installed. Restart to use it."}},
		{"newer with v", true, "1.2.0", ok("v1.3.0"), []string{"Version 1.3.0 was installed. Restart to use it."}},
		{"same", true, "1.2.0", ok("1.2.0"), nil},
		{"older", true, "1.2.0", ok("1.1.0"), nil},
		{"unreadable", true, "1.2.0", func() (string, error) { return "", errors.New("exec failed") }, nil},
		{"empty output", true, "1.2.0", ok("  "), nil},
		{"not a version", true, "1.2.0", ok("garbage"), nil},
		{"dev build", true, "dev", ok("1.3.0"), nil},
		{"not a terminal", false, "1.2.0", ok("1.3.0"), nil},
		{"no reader", true, "1.2.0", nil, nil},
	} {
		got := exitVersionLines(c.tty, c.own, c.read)
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestExitVersionLineComesAfterTheResumeLine(t *testing.T) {
	lines := append(exitLines("ses_1", true, "1.0.0", "1.0.0"),
		exitVersionLines(true, "1.0.0", func() (string, error) { return "1.1.0", nil })...)
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "Resume this session") || !strings.HasPrefix(lines[1], "Version 1.1.0") {
		t.Fatalf("lines %q", lines)
	}
}

func TestAttentionEffectsPlayTheSoundAndRingOncePerRequest(t *testing.T) {
	var out bytes.Buffer
	var ran []string
	player := term.SoundPlayer{
		GOOS:     "linux",
		LookPath: func(n string) (string, error) { return "/bin/" + n, nil },
		Run: func(_ context.Context, path string, _ ...string) error {
			ran = append(ran, path)
			return nil
		},
		TempDir: t.TempDir(),
		Bell:    &out,
	}
	r := &app.Runner{}
	registerAttention(r, player, &out)
	r.Run(t.Context(), store.NewEffect(store.EffSound, "event", "done", "volume", "0.3"))
	if len(ran) != 1 || ran[0] != "/bin/paplay" || out.Len() != 0 {
		t.Fatalf("ran %v bell %q", ran, out.String())
	}
	// Without a working player the sound is the bell, with no error toast.
	player.Run = func(context.Context, string, ...string) error { return errors.New("exit 1") }
	r = &app.Runner{}
	registerAttention(r, player, &out)
	if msgs := r.Run(t.Context(), store.NewEffect(store.EffSound, "event", "error", "volume", "0.5")); len(msgs) != 0 {
		t.Fatalf("messages %v", msgs)
	}
	if out.String() != "\a" {
		t.Fatalf("fallback bell %q", out.String())
	}
	out.Reset()
	for i := 0; i < 3; i++ {
		r.Run(t.Context(), store.NewEffect(store.EffBell, "id", "permission:p1"))
	}
	r.Run(t.Context(), store.NewEffect(store.EffBell, "id", "question:q1"))
	if out.String() != "\a\a" {
		t.Fatalf("bells %q", out.String())
	}
}

func TestTUIRunnerHasTheAttentionHandlers(t *testing.T) {
	r := newTUIRunner(tuiLaunch{}, &bytes.Buffer{}, func(string) string { return "" })
	if r.Custom[store.EffSound] == nil || r.Custom[store.EffBell] == nil {
		t.Fatal("attention handlers are not registered")
	}
}

// The launcher registers the dialog effects, the pins and the sidebar MCP
// effect itself, so the root does not swap its runner at the first message.
func TestBuildTUIRegistryWiresDialogEffectsPinsAndMCP(t *testing.T) {
	client, err := api.New("http://127.0.0.1:1", "u", "")
	if err != nil {
		t.Fatal(err)
	}
	th, err := theme.NewActive()
	if err != nil {
		t.Fatal(err)
	}
	files := statefiles.NewMemory()
	runner := newTUIRunner(tuiLaunch{Client: client}, &bytes.Buffer{}, func(string) string { return "" })
	buildTUIRegistry(tuiLaunch{Client: client, Files: files, Theme: th, Prefs: prefs.Default()}, runner)
	for _, k := range []store.EffectKind{dialogs.EffOpenLoad, dialogs.EffFork, dialogs.EffExport, app.EffSidebarMCP, panels.EffQueueMove, panels.EffQueueCancel} {
		if runner.Custom[k] == nil {
			t.Errorf("no handler for %s", k)
		}
	}
	if dialogs.Pins() != dialogs.PinStore(files.Pins()) {
		t.Error("the pin store is not the one of the state files")
	}
	dialogs.SetPinStore(statefiles.NewMemoryPins())
}

// buildVersioned builds the binary with the given version number.
func buildVersioned(t *testing.T, version string) string {
	t.Helper()
	goBin, err := exec.LookPath("go")
	if err != nil {
		goBin = "/usr/local/go/bin/go"
	}
	bin := filepath.Join(t.TempDir(), "bellu")
	out, err := exec.Command(goBin, "build", "-ldflags", "-X main.version="+version, "-o", bin, ".").CombinedOutput()
	if err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	return bin
}

// TestTUIPTYExitPrintsTheInstalledVersionLine replaces the running binary the
// way `bellu update` does and checks the line printed after the TUI left the
// alternate screen (Requirement 21.152).
func TestTUIPTYExitPrintsTheInstalledVersionLine(t *testing.T) {
	if testing.Short() || bellud == "" {
		t.Skip("PTY test skipped in -short mode")
	}
	for _, c := range []struct {
		name, installed string
		want            bool
	}{{"newer", "1.1.0", true}, {"same", "1.0.0", false}} {
		t.Run(c.name, func(t *testing.T) {
			bin := buildVersioned(t, "1.0.0")
			saved := bellud
			bellud = bin
			t.Cleanup(func() { bellud = saved })
			core := ptyFakeCore(t)
			p := startPTY(t, "tui", "--url", core.URL)
			p.ready()
			next := bin + ".new"
			script := "#!/bin/sh\necho " + c.installed + "\n"
			if err := os.WriteFile(next, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(next, bin); err != nil {
				t.Fatal(err)
			}
			if _, err := p.tty.Write([]byte{0x18}); err != nil {
				t.Fatal(err)
			}
			time.Sleep(50 * time.Millisecond)
			if _, err := p.tty.Write([]byte("q")); err != nil {
				t.Fatal(err)
			}
			if err := p.wait(10 * time.Second); exitCode(err) != 0 {
				t.Fatalf("exit=%v output=%q", err, p.output())
			}
			o := p.output()
			line := "Version " + c.installed + " was installed. Restart to use it."
			i := strings.LastIndex(o, altOff)
			if i < 0 {
				t.Fatalf("alternate screen not left: %q", o)
			}
			if got := strings.Contains(o[i:], line); got != c.want {
				t.Fatalf("version line present=%v, want %v after the alternate screen: %q", got, c.want, o[i:])
			}
		})
	}
}

type fakeCrash struct{ path, report string }

func (f fakeCrash) CrashExit() (string, string) { return f.path, f.report }

func TestCrashExitLinesPrintTheLogPath(t *testing.T) {
	got := crashExitLines(fakeCrash{path: "/data/tui-crash-1.log", report: "boom\n"})
	if len(got) != 2 || got[1] != "log: /data/tui-crash-1.log" {
		t.Fatalf("lines = %q", got)
	}
	got = crashExitLines(fakeCrash{report: "boom\nstack\n"})
	if len(got) != 2 || got[1] != "boom\nstack" {
		t.Fatalf("fallback = %q", got)
	}
	if got := crashExitLines(fakeCrash{}); got != nil {
		t.Fatalf("no crash printed %q", got)
	}
}
