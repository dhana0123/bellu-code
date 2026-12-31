package sandbox

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/proc"
)

var (
	hostOnce   sync.Once
	hostMode   EgressMode
	hostReason string
)

func hostPlatform() Platform {
	return Platform{
		GOOS: runtime.GOOS,
		Executable: func(p string) bool {
			fi, err := os.Stat(p)
			return err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0
		},
		Probe: probeSeatbelt,
	}
}

// probeSeatbelt runs /usr/bin/true under a network-denying profile.
func probeSeatbelt(execPath string) error {
	prof, err := SeatbeltProfile("")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, execPath, "-p", prof, "/usr/bin/true")
	proc.Hide(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := string(out)
		if len(msg) > 200 {
			msg = msg[:200]
		}
		if msg != "" {
			return errors.New(err.Error() + ": " + msg)
		}
		return err
	}
	return nil
}

// HostEgress returns the egress mode of this host and, for EgressNone, the
// reason. The result is computed once per process.
func HostEgress() (EgressMode, string) {
	hostOnce.Do(func() { hostMode, hostReason = SelectEgress(hostPlatform()) })
	return hostMode, hostReason
}

// EgressEnforced reports whether the child's network is confined on this host.
func EgressEnforced() bool {
	m, _ := HostEgress()
	return m != EgressNone
}

// resolveSock resolves symlinks in the socket's directory because seatbelt
// matches real paths (macOS /var and /tmp are symlinks into /private).
func resolveSock(sock string) string {
	if sock == "" {
		return ""
	}
	if d, err := filepath.EvalSymlinks(filepath.Dir(sock)); err == nil {
		return filepath.Join(d, filepath.Base(sock))
	}
	return sock
}
