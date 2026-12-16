package sandbox

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// EgressMode names how the platform confines the child's network (Req 32.3).
type EgressMode string

const (
	// EgressNetns is a Linux network namespace (CLONE_NEWNET).
	EgressNetns EgressMode = "netns"
	// EgressSeatbelt is macOS sandbox-exec with a generated profile.
	EgressSeatbelt EgressMode = "seatbelt"
	// EgressNone means egress is not enforced; bellud records egress_not_enforced.
	EgressNone EgressMode = "none"
)

// SeatbeltExec is the fixed absolute path of Apple's sandbox-exec.
const SeatbeltExec = "/usr/bin/sandbox-exec"

// Platform is the host surface egress selection depends on. Tests inject fakes.
type Platform struct {
	GOOS string
	// Stat reports whether path exists and is executable.
	Executable func(path string) bool
	// Probe runs a trivial command under sandbox-exec; nil error means the
	// kernel accepted a profile (sandbox-exec can exist but be blocked, for
	// example when bellud itself already runs inside a seatbelt sandbox).
	Probe func(execPath string) error
}

// SelectEgress picks the strongest enforceable mode for p and, when it is
// EgressNone, the reason to log.
func SelectEgress(p Platform) (EgressMode, string) {
	switch p.GOOS {
	case "linux":
		return EgressNetns, ""
	case "darwin":
		if p.Executable == nil || !p.Executable(SeatbeltExec) {
			return EgressNone, "sandbox-exec not found"
		}
		if p.Probe == nil {
			return EgressNone, "sandbox-exec not probed"
		}
		if err := p.Probe(SeatbeltExec); err != nil {
			return EgressNone, "sandbox-exec unusable: " + err.Error()
		}
		return EgressSeatbelt, ""
	case "windows":
		return EgressNone, "Windows has no unprivileged per-process network filter without cgo or admin rights"
	default:
		return EgressNone, "no network confinement available on " + p.GOOS
	}
}

// SeatbeltProfile returns an SBPL profile that allows everything except
// network access, then re-allows outbound connections to the one proxy Unix
// socket (none when sock is empty). Later rules win in SBPL, so the deny comes
// first. Only the socket path is interpolated, after strict validation.
func SeatbeltProfile(sock string) (string, error) {
	var b strings.Builder
	b.WriteString("(version 1)\n(allow default)\n(deny network*)\n")
	if sock == "" {
		return b.String(), nil
	}
	if !filepath.IsAbs(sock) {
		return "", errors.New("sandbox: proxy socket path must be absolute")
	}
	for _, r := range sock {
		if r < 0x20 || r == 0x7f || r == '"' || r == '\\' {
			return "", fmt.Errorf("sandbox: proxy socket path has an unsupported character %q", r)
		}
	}
	fmt.Fprintf(&b, "(allow network-outbound (remote unix-socket (path-literal %q)))\n", sock)
	return b.String(), nil
}

// seatbeltCommandArgs returns the sandbox-exec argv that runs binary+args
// under the profile for sock.
func seatbeltCommandArgs(sock, binary string, args []string) ([]string, error) {
	prof, err := SeatbeltProfile(sock)
	if err != nil {
		return nil, err
	}
	out := append([]string{"-p", prof, "--", binary}, args...)
	return out, nil
}
