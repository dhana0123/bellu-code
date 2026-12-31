//go:build !windows

package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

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
