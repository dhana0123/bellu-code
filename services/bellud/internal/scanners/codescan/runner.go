package codescan

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/bellu/bellucode/services/bellud/internal/config"
	"github.com/bellu/bellucode/services/bellud/internal/scanners"
)

const (
	foxguardBinaryName = "foxguard"
	foxguardPathEnv    = "BELLU_FOXGUARD_PATH"
	stderrLimit        = 4096
	killGrace          = 5 * time.Second
	versionTimeout     = 5 * time.Second
	versionLimit       = 1024
	noIsolationWarning = "network isolation unavailable on this host"
)

// successExitCodes is an explicit allow-list: 0 (no findings) and 1 (findings
// present). Every other status, including termination by signal, is a failure.
var successExitCodes = map[int]bool{0: true, 1: true}

// Failure categories carried by RunError.
const (
	CategoryNotFound        = "not_found"
	CategoryOverrideInvalid = "override_invalid"
	CategoryUnsafeInput     = "unsafe_input"
	CategoryStartFailed     = "start_failed"
	CategoryExitFailure     = "exit_failure"
	CategorySignal          = "signal"
	CategoryTimeout         = "timeout"
	CategoryOutputLimit     = "output_limit"
)

// RunError is a Foxguard runner failure. Reason is the scanners.Reason*
// value for the job; Category names the cause for the Scanner_Error_Row.
// No partial output is ever returned alongside a RunError.
type RunError struct {
	Reason   string
	Category string
	Msg      string
}

func (e *RunError) Error() string { return fmt.Sprintf("foxguard: %s: %s", e.Category, e.Msg) }

// RunResult is the outcome of a successful run.
type RunResult struct {
	SARIF    []byte
	Version  string   // observed Foxguard version, empty if it could not be read
	Warnings []string // for example, network isolation unavailable
}

// Runner runs the Foxguard binary against a repository.
type Runner struct {
	opts Options

	// Seams for tests.
	getenv     func(string) (string, bool)
	executable func() (string, error)
	lookPath   func(string) (string, error)
}

// NewRunner returns a Runner using opts.
func NewRunner(opts Options) *Runner {
	return &Runner{opts: opts, getenv: os.LookupEnv, executable: os.Executable, lookPath: exec.LookPath}
}

func isExecutableFile(p string) error {
	fi, err := os.Stat(p)
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return errors.New("not a regular file")
	}
	if fi.Mode().Perm()&0o111 == 0 {
		return errors.New("not executable")
	}
	return nil
}

// Locate resolves the Foxguard binary. The configured override
// (code_scan.foxguard_path, else BELLU_FOXGUARD_PATH) is terminal: when set and
// invalid there is no fallthrough. Otherwise the executable's directory and
// then PATH are tried. A miss lists every source tried.
func (r *Runner) Locate() (string, error) {
	override, src := strings.TrimSpace(r.opts.FoxguardPath), "code_scan.foxguard_path"
	if override == "" {
		if v, ok := r.getenv(foxguardPathEnv); ok && strings.TrimSpace(v) != "" {
			override, src = strings.TrimSpace(v), foxguardPathEnv
		}
	}
	if override != "" {
		if err := isExecutableFile(override); err != nil {
			return "", &RunError{Reason: scanners.ReasonScannerError, Category: CategoryOverrideInvalid,
				Msg: fmt.Sprintf("%s=%q is not usable: %v", src, override, err)}
		}
		return override, nil
	}

	var tried []string
	tried = append(tried, "code_scan.foxguard_path (unset)", foxguardPathEnv+" (unset)")
	if exe, err := r.executable(); err == nil {
		cand := filepath.Join(filepath.Dir(exe), foxguardBinaryName)
		if err := isExecutableFile(cand); err == nil {
			return cand, nil
		}
		tried = append(tried, "executable directory: "+cand)
	} else {
		tried = append(tried, "executable directory (executable path unknown)")
	}
	if p, err := r.lookPath(foxguardBinaryName); err == nil {
		if err := isExecutableFile(p); err == nil {
			return p, nil
		}
	}
	tried = append(tried, "PATH lookup of "+foxguardBinaryName)
	return "", &RunError{Reason: scanners.ReasonScannerError, Category: CategoryNotFound,
		Msg: "binary not found; tried: " + strings.Join(tried, "; ")}
}

// environ builds the child environment from the allow-list names only,
// dropping any name config rejects.
func (r *Runner) environ() []string {
	var env []string
	for _, name := range r.opts.EnvAllowlist {
		if config.ValidateEnvAllowlistName(name) != nil {
			continue
		}
		if v, ok := r.getenv(name); ok {
			env = append(env, name+"="+v)
		}
	}
	return env
}

// limitedWriter keeps at most max bytes and reports whether more arrived.
type limitedWriter struct {
	mu       sync.Mutex
	buf      bytes.Buffer
	max      int64
	overflow bool
	onOver   func()
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	room := w.max - int64(w.buf.Len())
	if int64(len(p)) > room {
		if room > 0 {
			w.buf.Write(p[:room])
		}
		if !w.overflow {
			w.overflow = true
			if w.onOver != nil {
				w.onOver()
			}
		}
		return len(p), nil
	}
	w.buf.Write(p)
	return len(p), nil
}

func (w *limitedWriter) bytes() []byte {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]byte(nil), w.buf.Bytes()...)
}

func (w *limitedWriter) over() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.overflow
}

func (r *Runner) newCmd(ctx context.Context, bin, dir string, args []string, isolate bool) *exec.Cmd {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = r.environ()
	cmd.Stdin = nil
	setProcAttrs(cmd, isolate)
	cmd.Cancel = func() error { killGroup(cmd); return nil }
	cmd.WaitDelay = killGrace
	return cmd
}

// Run scans repoPath and returns the raw SARIF. On any failure the returned
// error is a *RunError (or ctx.Err() on caller cancellation) and no output is
// returned, so no partial findings can be persisted.
func (r *Runner) Run(ctx context.Context, repoPath string) (RunResult, error) {
	var res RunResult
	if strings.HasPrefix(repoPath, "-") {
		return res, &RunError{Reason: scanners.ReasonUnsafeInput, Category: CategoryUnsafeInput,
			Msg: "repository path begins with '-'"}
	}
	abs, err := filepath.Abs(repoPath)
	if err != nil {
		return res, &RunError{Reason: scanners.ReasonScannerError, Category: CategoryStartFailed, Msg: err.Error()}
	}
	if fi, err := os.Stat(abs); err != nil || !fi.IsDir() {
		return res, &RunError{Reason: scanners.ReasonScannerError, Category: CategoryStartFailed,
			Msg: "repository path is not an accessible directory"}
	}
	bin, err := r.Locate()
	if err != nil {
		return res, err
	}

	res.Version = r.observeVersion(ctx, bin, abs)

	timeout := r.opts.FoxguardTimeout
	if timeout <= 0 {
		timeout = 600 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	max := r.opts.MaxSARIFBytes
	if max <= 0 {
		max = 64 << 20
	}
	args := []string{abs, "--format", "sarif"}

	isolate := netIsolationSupported
	for {
		var cmd *exec.Cmd
		stdout := &limitedWriter{max: max}
		stderr := &limitedWriter{max: stderrLimit}
		cmd = r.newCmd(runCtx, bin, abs, args, isolate)
		stdout.onOver = func() { killGroup(cmd) }
		cmd.Stdout, cmd.Stderr = stdout, stderr

		if err := cmd.Start(); err != nil {
			if isolate {
				// Not permitted to create a network namespace: run without it.
				isolate = false
				res.Warnings = append(res.Warnings, noIsolationWarning)
				continue
			}
			return RunResult{}, &RunError{Reason: scanners.ReasonScannerError, Category: CategoryStartFailed, Msg: err.Error()}
		}
		if !isolate && !netIsolationSupported && len(res.Warnings) == 0 {
			res.Warnings = append(res.Warnings, noIsolationWarning)
		}
		werr := cmd.Wait()
		killGroup(cmd) // reap stray children

		switch {
		case ctx.Err() != nil:
			return RunResult{}, ctx.Err()
		case errors.Is(runCtx.Err(), context.DeadlineExceeded):
			return RunResult{}, &RunError{Reason: scanners.ReasonTimeout, Category: CategoryTimeout,
				Msg: fmt.Sprintf("scan exceeded %s", timeout)}
		case stdout.over():
			return RunResult{}, &RunError{Reason: scanners.ReasonScannerError, Category: CategoryOutputLimit,
				Msg: fmt.Sprintf("output limit of %d bytes exceeded", max)}
		}
		if werr != nil {
			var ee *exec.ExitError
			if errors.As(werr, &ee) {
				code := ee.ExitCode()
				if code == -1 {
					return RunResult{}, &RunError{Reason: scanners.ReasonScannerError, Category: CategorySignal,
						Msg: "terminated by signal: " + ee.Error() + stderrSuffix(stderr)}
				}
				if !successExitCodes[code] {
					return RunResult{}, &RunError{Reason: scanners.ReasonScannerError, Category: CategoryExitFailure,
						Msg: fmt.Sprintf("exit status %d%s", code, stderrSuffix(stderr))}
				}
			} else {
				return RunResult{}, &RunError{Reason: scanners.ReasonScannerError, Category: CategoryExitFailure, Msg: werr.Error()}
			}
		}
		res.SARIF = stdout.bytes()
		return res, nil
	}
}

func stderrSuffix(w *limitedWriter) string {
	s := strings.TrimSpace(string(w.bytes()))
	if s == "" {
		return ""
	}
	return ": " + s
}

// observeVersion runs `<binary> --version` and returns the first output line.
// Failure yields "" and never fails the scan.
func (r *Runner) observeVersion(ctx context.Context, bin, dir string) string {
	vctx, cancel := context.WithTimeout(ctx, versionTimeout)
	defer cancel()
	out := &limitedWriter{max: versionLimit}
	cmd := r.newCmd(vctx, bin, dir, []string{"--version"}, false)
	cmd.Stdout = out
	if err := cmd.Run(); err != nil {
		return ""
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(out.bytes())), "\n")
	return strings.TrimSpace(line)
}
