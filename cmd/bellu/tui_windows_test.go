//go:build windows

package main

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// Windows lifecycle coverage is limited to the non-terminal check. Driving
// the alternate screen, Ctrl+C and resize through ConPTY (for example with
// golang.org/x/sys/windows CreatePseudoConsole) is future work.
func TestTUIWindowsNonTerminalExits(t *testing.T) {
	if testing.Short() || bellud == "" {
		t.Skip("skipped in -short mode")
	}
	var out, errOut bytes.Buffer
	cmd := exec.Command(bellud, "tui", "--url", "http://127.0.0.1:1")
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), "USERPROFILE="+t.TempDir())
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err == nil {
		t.Fatal("want non-zero exit")
	}
	if !strings.Contains(errOut.String(), "interactive terminal") {
		t.Fatalf("stderr=%q", errOut.String())
	}
}
