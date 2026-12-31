package sandbox

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/dhana0123/bellu-code/internal/proc"
)

// envGOOS is the platform BuildEnv targets; tests change it.
var envGOOS = runtime.GOOS

// windowsSystemEnv names the variables a Windows process needs to load system
// DLLs, resolve hosts and start TLS (Winsock and crypto read SystemRoot), and
// to run programs such as git. They hold no user secrets.
var windowsSystemEnv = []string{"SystemRoot", "windir", "SystemDrive", "PATHEXT", "ComSpec", "NUMBER_OF_PROCESSORS", "PROCESSOR_ARCHITECTURE"}

// SystemEnv returns PATH, NO_COLOR and, on Windows, the system variables above.
// It is the environment of probes such as `bellu-scan --version`.
func SystemEnv(get func(string) string) []string {
	if get == nil {
		get = os.Getenv
	}
	env := []string{"PATH=" + get("PATH"), "NO_COLOR=1"}
	if envGOOS == "windows" {
		for _, k := range windowsSystemEnv {
			if v := get(k); v != "" {
				env = append(env, k+"="+v)
			}
		}
	}
	return env
}

// Environment names passed to bellu-scan.
const (
	EnvBSKGKey    = "BELLU_SCAN_BSKG_KEY"
	EnvBSKGURL    = "BELLU_SCAN_BSKG_URL"
	EnvProxyUnix  = "BELLU_SCAN_PROXY_UNIX"
	EnvOffline    = "BELLU_SCAN_OFFLINE"
	envKeyRedacts = "[redacted]"
)

// Params describes one bellu-scan invocation.
type Params struct {
	Binary    string
	Target    string   // absolute directory to scan
	Engines   []string // from enabled Kinds
	HomeDir   string   // private scratch dir used as HOME and TMPDIR
	BSKGURL   string
	BSKGKey   string // env only, never argv
	ProxySock string // empty: no egress at all
	Offline   bool
	NoOSVFall bool
	// CacheHome, when set, is HOME instead of HomeDir, so bellu-scan keeps its
	// file cache (~/.cache/bellu-scan) between runs. TMPDIR stays HomeDir.
	CacheHome string
	// Incremental passes --incremental (Req 7 incremental scans).
	Incremental bool
	// Diff passes --diff=<ref>, Staged passes --staged (Req 6.11 to 6.16).
	Diff   string
	Staged bool
	// Baseline passes --baseline <file> (Req 6.7).
	Baseline string
	// GitHistory passes --git-history: the secrets engine also scans the
	// lines every commit reachable from HEAD added (Req 8.11, 9.5).
	GitHistory bool
	// Progress passes --progress: bellu-scan writes NDJSON progress lines to
	// fd 3, which the caller supplies through cmd.ExtraFiles.
	Progress bool
	// ProgressFile passes --progress-file=<path>: bellu-scan writes the same
	// lines to that file. Used on Windows, which cannot pass fd 3.
	ProgressFile string
	// Getenv reads the parent environment (default os.Getenv).
	Getenv func(string) string
}

// BuildEnv returns the child environment: a fixed allow-list, nothing inherited
// beyond PATH and LANG (Req 32.2, 32.15). It also returns warnings.
func BuildEnv(p Params) (env, warnings []string) {
	get := p.Getenv
	if get == nil {
		get = os.Getenv
	}
	path := get("PATH")
	if path == "" && envGOOS != "windows" {
		path = "/usr/local/bin:/usr/bin:/bin"
	}
	lang := get("LANG")
	if lang == "" {
		lang = "C.UTF-8"
	}
	home := p.HomeDir
	if p.CacheHome != "" {
		home = p.CacheHome
	}
	env = []string{"PATH=" + path, "HOME=" + home, "TMPDIR=" + p.HomeDir, "LANG=" + lang, "NO_COLOR=1"}
	if envGOOS == "windows" {
		// Without SystemRoot the child cannot resolve hosts or start TLS.
		// TEMP and TMP are the temp dir on Windows, USERPROFILE its home.
		for _, k := range windowsSystemEnv {
			if v := get(k); v != "" {
				env = append(env, k+"="+v)
			}
		}
		env = append(env, "TEMP="+p.HomeDir, "TMP="+p.HomeDir, "USERPROFILE="+home)
	}
	if p.BSKGURL != "" {
		env = append(env, EnvBSKGURL+"="+p.BSKGURL)
		if p.BSKGKey != "" {
			env = append(env, EnvBSKGKey+"="+p.BSKGKey)
		} else {
			warnings = append(warnings, "no BSKG API key configured; vuln engine uses the public OSV API")
		}
	}
	if p.ProxySock != "" {
		env = append(env, EnvProxyUnix+"="+p.ProxySock)
	}
	if p.Offline {
		env = append(env, EnvOffline+"=1")
	}
	return env, warnings
}

// BuildArgs returns argv without a program name: JSON output, no --fail-on, no
// secrets (Req 32.8, 32.17, 32.18). A target starting with '-' is refused.
func BuildArgs(p Params) ([]string, error) {
	if !strings.HasPrefix(p.Target, "/") && !(len(p.Target) > 2 && p.Target[1] == ':') {
		return nil, errors.New("sandbox: target must be absolute")
	}
	args := []string{"scan", "--format", "json"}
	if len(p.Engines) > 0 {
		args = append(args, "--engines", strings.Join(p.Engines, ","))
	}
	if p.NoOSVFall {
		args = append(args, "--no-osv-fallback")
	}
	if p.Offline {
		args = append(args, "--offline")
	}
	if p.Incremental {
		args = append(args, "--incremental")
	}
	switch {
	case p.Diff != "" && p.Staged:
		return nil, errors.New("sandbox: --diff and --staged exclude each other")
	case p.Diff != "":
		// The "=" form keeps a ref that starts with '-' from being read as a flag.
		if strings.HasPrefix(p.Diff, "-") {
			return nil, errors.New("sandbox: diff ref must not start with '-'")
		}
		args = append(args, "--diff="+p.Diff)
	case p.Staged:
		args = append(args, "--staged")
	}
	if p.Baseline != "" {
		args = append(args, "--baseline="+p.Baseline)
	}
	if p.GitHistory {
		args = append(args, "--git-history")
	}
	switch {
	case p.Progress && p.ProgressFile != "":
		return nil, errors.New("sandbox: --progress and --progress-file exclude each other")
	case p.Progress:
		args = append(args, "--progress")
	case p.ProgressFile != "":
		args = append(args, "--progress-file="+p.ProgressFile)
	}
	args = append(args, "--", p.Target)
	if p.BSKGKey != "" {
		for _, a := range args {
			if strings.Contains(a, p.BSKGKey) {
				return nil, errors.New("sandbox: refusing to put the BSKG key in argv")
			}
		}
	}
	return args, nil
}

// Command builds the child process: no shell, allow-listed env, own process
// group and a confined network: a new network namespace on Linux, a seatbelt
// profile on macOS. Call Attach after Start.
func Command(p Params, isolateNet bool) (*exec.Cmd, []string, error) {
	args, err := BuildArgs(p)
	if err != nil {
		return nil, nil, err
	}
	cmd := exec.Command(p.Binary, args...)
	if mode, _ := HostEgress(); isolateNet && mode == EgressSeatbelt {
		wrapped, err := seatbeltCommandArgs(resolveSock(p.ProxySock), p.Binary, args)
		if err != nil {
			return nil, nil, err
		}
		cmd = exec.Command(SeatbeltExec, wrapped...)
	}
	cmd.Dir = p.HomeDir
	var warns []string
	cmd.Env, warns = BuildEnv(p)
	setProcAttrs(cmd, isolateNet)
	proc.Hide(cmd)
	return cmd, warns, nil
}

// Scrub removes the key from text such as a stderr excerpt.
func Scrub(s, key string) string {
	if key == "" {
		return s
	}
	return strings.ReplaceAll(s, key, envKeyRedacts)
}

// String implements fmt.Stringer so a Params never prints the key.
func (p Params) String() string {
	return fmt.Sprintf("sandbox.Params{target=%q engines=%v}", p.Target, p.Engines)
}
