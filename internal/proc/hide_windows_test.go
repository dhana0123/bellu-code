//go:build windows

package proc

import (
	"os/exec"
	"syscall"
	"testing"

	"pgregory.net/rapid"
)

const createNewProcessGroup = 0x00000200

func TestHideAddsNoWindowKeepsFlags(t *testing.T) {
	cmd := exec.Command("cmd")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNewProcessGroup}
	Hide(cmd)
	f := cmd.SysProcAttr.CreationFlags
	if f&createNoWindow == 0 || f&createNewProcessGroup == 0 {
		t.Fatalf("flags = %#x", f)
	}
}

func TestHideNilSysProcAttr(t *testing.T) {
	cmd := exec.Command("cmd")
	Hide(cmd)
	if cmd.SysProcAttr == nil || cmd.SysProcAttr.CreationFlags != createNoWindow {
		t.Fatalf("SysProcAttr = %+v", cmd.SysProcAttr)
	}
}

// Validates: Requirements 2.3, 3.6
func TestPropHideOnlyAddsNoWindow(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		in := rapid.Uint32().Draw(t, "flags")
		cmd := exec.Command("cmd")
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: in}
		Hide(cmd)
		if got := cmd.SysProcAttr.CreationFlags; got != in|createNoWindow {
			t.Fatalf("in %#x got %#x", in, got)
		}
	})
}
