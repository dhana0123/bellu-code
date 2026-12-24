package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/dhana0123/bellu-code/internal/core/hook"
	"github.com/dhana0123/bellu-code/internal/core/shell"
)

const (
	// ShellName is the tool name the model calls.
	ShellName = "shell"
	// ShellDefaultTimeout applies when a call sets no timeout.
	ShellDefaultTimeout = 2 * time.Minute
	// ShellMaxTimeout caps the foreground wait (OpenCode MAX_TIMEOUT_MS).
	ShellMaxTimeout = 10 * time.Minute
	// BackgroundInstruction follows the result of a background command
	// (OpenCode BACKGROUND_INSTRUCTION).
	BackgroundInstruction = "You will be notified automatically when the command finishes. The notification will include the command's output. Unless the user explicitly asks otherwise, DO NOT poll for completion, even if you need the final result to continue. Repeatedly sleeping and reading or searching the output file is polling, not useful work. You may read the current output if it lets you do useful work now, but do not repeatedly check it while waiting for the command to finish. Keep working on anything that does not depend on the result. If you have nothing else to do, end your response; you will be resumed automatically when the command finishes."
	// shellKillGrace is how long a command gets between SIGTERM and SIGKILL.
	shellKillGrace = shell.KillGrace
	// shellMaxOutput caps the output returned to the model; the tail is kept.
	shellMaxOutput = 50 * 1024
)

// ClampForegroundTimeout is the foreground wait for a timeout in
// milliseconds: the default when unset or not positive, at most
// ShellMaxTimeout.
func ClampForegroundTimeout(ms *int64) time.Duration {
	if ms == nil || *ms <= 0 {
		return ShellDefaultTimeout
	}
	if *ms >= ShellMaxTimeout.Milliseconds() {
		return ShellMaxTimeout
	}
	return time.Duration(*ms) * time.Millisecond
}

// ShellInput is the input of the shell tool.
type ShellInput struct {
	Command string `json:"command"`
	Workdir string `json:"workdir,omitempty"`
	// Timeout is in milliseconds; 0 disables the timeout.
	Timeout *int64 `json:"timeout,omitempty"`
	// Background runs the command in the background and returns at once.
	Background bool `json:"background,omitempty"`
}

// Shell runs a command in its own process group.
type Shell struct {
	paths *Paths
	// Env is added to the environment of every command (KEY=VALUE).
	Env []string
	// Hooks fires shell.before for every command; its handlers may change
	// the working folder and the added environment. Nil fires nothing.
	Hooks *hook.Runner
	// Registry keeps background commands. Nil runs every command in the
	// foreground and stops it at its timeout.
	Registry *shell.Registry
}

// NewShell builds the shell tool. Commands start in the project root unless a
// call sets workdir.
func NewShell(paths *Paths) *Shell { return &Shell{paths: paths} }

func (*Shell) Name() string { return ShellName }

func (*Shell) Description() string {
	return strings.Join([]string{
		"Execute a shell command and return its combined output.",
		fmt.Sprintf("Commands run on %s using %s.", shellOS(), filepath.Base(selectShell().path)),
		"Quote file paths containing spaces or special characters.",
		"Prefer dedicated tools over shell commands when possible.",
		"Long output is truncated to its last part.",
		"Commands still running after their timeout move to the background.",
		"Background commands return immediately, and you will be notified when they complete.",
		"The current session ID is available in the BELLU_SESSION_ID environment variable.",
	}, " ")
}

func (*Shell) InputSchema() *jsonschema.Schema {
	zero := 0.0
	return &jsonschema.Schema{
		Type: "object",
		Properties: map[string]*jsonschema.Schema{
			"command":    {Type: "string", Description: "Shell command string to execute"},
			"workdir":    {Type: "string", Description: "Working directory to execute the command in. Defaults to the project root. When possible, avoid changing directories in the command and set the working directory here instead."},
			"timeout":    {Type: "integer", Minimum: &zero, Description: fmt.Sprintf("Optional timeout in milliseconds. The foreground wait defaults to %d and is capped at %d (10 minutes). After that, the command moves to the background and you will be notified when it finishes. With background: true, an explicit timeout stops the command.", ShellDefaultTimeout.Milliseconds(), ShellMaxTimeout.Milliseconds())},
			"background": {Type: "boolean", Description: "Run the command in the background and return immediately (useful for dev servers and long-running builds). You do not need to use '&' at the end of the command when using this parameter. You will be notified when it completes. DO NOT poll for completion."},
		},
		Required: []string{"command"},
	}
}

func (*Shell) Target(input json.RawMessage) (Target, error) {
	var in ShellInput
	if err := json.Unmarshal(input, &in); err != nil {
		return Target{}, err
	}
	return Target{Kind: TargetCommand, Value: in.Command}, nil
}

// Run executes the command. A non-zero exit, a signal and a timeout are error
// results that carry the captured output. Cancelling ctx terminates the
// process group (SIGTERM, then SIGKILL after one second) and returns ctx.Err().
func (s *Shell) Run(ctx context.Context, call Call) (Result, error) {
	var in ShellInput
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return Result{}, err
	}
	if strings.TrimSpace(in.Command) == "" {
		return ErrorResult("command is empty"), nil
	}
	dir := s.paths.Root()
	if in.Workdir != "" {
		abs, _, err := s.paths.Resolve(in.Workdir)
		if err != nil {
			return ErrorResult("Unable to resolve working directory %s: %v", in.Workdir, err), nil
		}
		dir = abs
	}
	added := append([]string{"AGENT=1", "BELLU=1", "BELLU_SESSION_ID=" + call.SessionID}, s.Env...)
	if s.Hooks.Has(hook.ShellBefore) {
		edit := &hook.ShellEdit{Command: in.Command, Dir: dir, Env: envMap(added)}
		_ = s.Hooks.Fire(ctx, &hook.Event{Point: hook.ShellBefore, SessionID: call.SessionID,
			Tool: ShellName, CallID: call.ID, Shell: edit})
		if edit.Dir != "" {
			dir = edit.Dir
		}
		added = envList(edit.Env)
	}
	if st, err := os.Stat(dir); err != nil {
		return ErrorResult("Working directory does not exist: %s", dir), nil
	} else if !st.IsDir() {
		return ErrorResult("Working directory is not a directory: %s", dir), nil
	}

	sh := selectShell()
	reg := s.Registry
	if inCodeMode(ctx) {
		reg = nil // a Code Mode command is never moved to the background
	}

	if in.Background && reg != nil {
		var spec shell.Spec
		spec.Command, spec.Workdir, spec.SessionID = in.Command, dir, call.SessionID
		spec.Env, spec.Shell, spec.Args = added, sh.path, sh.args
		if in.Timeout != nil && *in.Timeout > 0 {
			spec.Timeout = time.Duration(*in.Timeout) * time.Millisecond
		}
		info, err := reg.Start(ctx, spec)
		if err != nil {
			return ErrorResult("Unable to start background command: %v", err), nil
		}
		return backgroundResult(info, 0), nil
	}

	// The foreground timeout: with a registry it is clamped and moves the
	// command to the background; without one it stops the command, and 0
	// disables it.
	timeout := ShellDefaultTimeout
	if reg != nil {
		timeout = ClampForegroundTimeout(in.Timeout)
	} else if in.Timeout != nil {
		timeout = time.Duration(*in.Timeout) * time.Millisecond
	}

	// The process runs under its own context so that a timeout that moves it
	// to the background does not cancel it when the call ends.
	procCtx, procCancel := context.WithCancel(context.Background())
	adopted := false
	defer func() {
		if !adopted {
			procCancel()
		}
	}()
	cmd := exec.CommandContext(procCtx, sh.path, append(append([]string{}, sh.args...), in.Command)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), added...)
	var out tailBuffer
	out.limit = shellMaxOutput
	var w io.Writer = &out
	if call.Progress != nil {
		cw := &chunkWriter{emit: func(s string) { call.Progress(map[string]any{ProgressOutputDelta: s}) }}
		defer cw.flush()
		w = io.MultiWriter(&out, cw)
	}
	rw := &redirectWriter{w: w}
	cmd.Stdout = rw
	cmd.Stderr = rw
	shell.ConfigureProcess(cmd)
	// Descendants that keep the pipe open must not hold Wait forever.
	cmd.WaitDelay = shellKillGrace + time.Second
	if err := cmd.Start(); err != nil {
		return ErrorResult("Unable to execute command: %v", err), nil
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	var timer <-chan time.Time
	if timeout > 0 {
		t := time.NewTimer(timeout)
		defer t.Stop()
		timer = t.C
	}
	var err error
	timedOut := false
	select {
	case err = <-done:
	case <-ctx.Done():
		procCancel()
		<-done
		return Result{}, ctx.Err()
	case <-timer:
		if reg != nil {
			var spec shell.Spec
			spec.Command, spec.Workdir, spec.SessionID = in.Command, dir, call.SessionID
			spec.Env, spec.Shell, spec.Args = added, sh.path, sh.args
			spec.Done, spec.Stop = done, func() { _ = cmd.Cancel() }
			rw.hold()
			info, aerr := reg.Adopt(spec, cmd, out.raw())
			rw.release()
			if aerr == nil {
				adopted = true
				return backgroundResult(info, timeout), nil
			}
		}
		timedOut = true
		procCancel()
		err = <-done
	}
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	text, truncated := out.result()
	meta := map[string]any{"truncated": truncated}
	if timedOut {
		meta["timeout"] = true
		notice := fmt.Sprintf("Command timed out after %s. If it needs longer and isn't waiting for input, rerun with a larger timeout.", timeout)
		return Result{Text: joinShellText(text, notice), IsError: true, Metadata: meta}, nil
	}
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code := ee.ExitCode()
			meta["exit"] = code
			return Result{Text: joinShellText(text, fmt.Sprintf("Exit code: %d", code)), IsError: true, Metadata: meta}, nil
		}
		return ErrorResult("Unable to execute command: %v", err), nil
	}
	meta["exit"] = 0
	return Result{Text: text, Metadata: meta}, nil
}

// backgroundText is OpenCode's text for a command that runs in the
// background. timeout is the foreground wait that elapsed, or 0.
func backgroundText(info shell.Info, timeout time.Duration) string {
	lines := []string{fmt.Sprintf("Command moved to the background (shell ID: %s).", info.ID)}
	if info.PID != 0 {
		lines = append(lines, fmt.Sprintf("PID: %d", info.PID))
	}
	lines = append(lines, "Output is streaming to: "+info.OutputFile)
	if timeout > 0 {
		lines = append(lines, "", fmt.Sprintf("The command did not finish within its timeout of %g seconds and was moved to the background. Do not start another copy while it is running.", timeout.Seconds()))
	}
	return strings.Join(lines, "\n")
}

// backgroundResult is the tool result of a command that runs in the background.
func backgroundResult(info shell.Info, timeout time.Duration) Result {
	meta := map[string]any{
		"shellID": info.ID, "output": info.OutputFile, "status": string(shell.StatusRunning),
		"background": true, "truncated": false,
	}
	if info.PID != 0 {
		meta["pid"] = info.PID
	}
	return Result{Text: backgroundText(info, timeout) + "\n\n" + BackgroundInstruction, Metadata: meta}
}

// redirectWriter forwards to w until Redirect switches it to the output file
// of a background shell. hold pauses writers while the head is copied.
type redirectWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (r *redirectWriter) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.w.Write(p)
}

// hold blocks Write until release. Redirect, called by Registry.Adopt
// between the two, does not lock.
func (r *redirectWriter) hold()    { r.mu.Lock() }
func (r *redirectWriter) release() { r.mu.Unlock() }

// Redirect implements shell.Redirector.
func (r *redirectWriter) Redirect(w io.Writer) { r.w = w }

type codeModeKey struct{}

// WithCodeMode marks ctx as belonging to a Code Mode program, whose shell
// commands are never moved to the background.
func WithCodeMode(ctx context.Context) context.Context {
	return context.WithValue(ctx, codeModeKey{}, true)
}

func inCodeMode(ctx context.Context) bool { return ctx.Value(codeModeKey{}) != nil }

// envMap turns KEY=VALUE entries into a map; later entries win.
func envMap(kv []string) map[string]string {
	m := make(map[string]string, len(kv))
	for _, e := range kv {
		if k, v, ok := strings.Cut(e, "="); ok && k != "" {
			m[k] = v
		}
	}
	return m
}

// envList turns a map into KEY=VALUE entries sorted by key.
func envList(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k, v := range m {
		if k != "" && !strings.Contains(k, "=") {
			out = append(out, k+"="+v)
		}
	}
	sort.Strings(out)
	return out
}

func joinShellText(output, notice string) string {
	if output == "" {
		return notice
	}
	return output + "\n\n" + notice
}

// ProgressOutputDelta is the Call.Progress metadata key under which the shell
// reports each chunk of output while the command runs.
const ProgressOutputDelta = "output_delta"

// chunkWriter hands written output to emit as valid UTF-8, holding back a
// character that a write cut in the middle.
type chunkWriter struct {
	emit func(string)
	mu   sync.Mutex
	part []byte
}

func (c *chunkWriter) Write(p []byte) (int, error) {
	c.mu.Lock()
	b := append(c.part, p...)
	cut := len(b)
	for i := 1; i <= utf8.UTFMax-1 && i <= len(b); i++ {
		r := b[len(b)-i:]
		if utf8.RuneStart(r[0]) {
			if !utf8.FullRune(r) {
				cut = len(b) - i
			}
			break
		}
	}
	c.part = append([]byte(nil), b[cut:]...)
	out := strings.ToValidUTF8(string(b[:cut]), "")
	c.mu.Unlock()
	if out != "" {
		c.emit(out)
	}
	return len(p), nil
}

// flush emits a held incomplete tail, dropping invalid bytes.
func (c *chunkWriter) flush() {
	c.mu.Lock()
	out := strings.ToValidUTF8(string(c.part), "")
	c.part = nil
	c.mu.Unlock()
	if out != "" {
		c.emit(out)
	}
}

// tailBuffer keeps the last limit bytes written to it.
type tailBuffer struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := len(p)
	b.buf.Write(p)
	if over := b.buf.Len() - b.limit; over > 0 {
		b.truncated = true
		b.buf.Next(over)
	}
	return n, nil
}

// raw returns the kept bytes without the truncation notice.
func (b *tailBuffer) raw() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]byte(nil), b.buf.Bytes()...)
}

func (b *tailBuffer) result() (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := strings.ToValidUTF8(b.buf.String(), "")
	if b.truncated {
		s = "[output truncated, showing the last part]\n" + s
	}
	return strings.TrimRight(s, "\n"), b.truncated
}

type shellChoice struct {
	path string
	args []string
}

func shellOS() string {
	switch runtime.GOOS {
	case "darwin":
		return "macOS"
	case "windows":
		return "Windows"
	case "linux":
		return "Linux"
	}
	return runtime.GOOS
}

// selectShell picks a POSIX-compatible shell: $SHELL when it is one, else bash
// from PATH, else /bin/sh. On Windows it prefers pwsh, powershell, Git Bash
// and then COMSPEC.
func selectShell() shellChoice {
	if runtime.GOOS == "windows" {
		if p, err := exec.LookPath("pwsh"); err == nil {
			return shellChoice{p, []string{"-NoProfile", "-Command"}}
		}
		if p, err := exec.LookPath("powershell"); err == nil {
			return shellChoice{p, []string{"-NoProfile", "-Command"}}
		}
		if p, err := exec.LookPath("bash"); err == nil {
			return shellChoice{p, []string{"-c"}}
		}
		comspec := os.Getenv("COMSPEC")
		if comspec == "" {
			comspec = "cmd.exe"
		}
		return shellChoice{comspec, []string{"/c"}}
	}
	if env := os.Getenv("SHELL"); env != "" && filepath.IsAbs(env) {
		if _, err := os.Stat(env); err == nil {
			switch filepath.Base(env) {
			case "bash", "dash", "ksh", "sh":
				return shellChoice{env, []string{"-c"}}
			case "zsh":
				// zsh aborts the whole line on an unmatched glob; bash passes it through.
				return shellChoice{env, []string{"+o", "nomatch", "-c"}}
			}
		}
	}
	if runtime.GOOS == "darwin" {
		return shellChoice{"/bin/zsh", []string{"+o", "nomatch", "-c"}}
	}
	if p, err := exec.LookPath("bash"); err == nil {
		return shellChoice{p, []string{"-c"}}
	}
	return shellChoice{"/bin/sh", []string{"-c"}}
}

// WithPaths returns the tool working in the folder of p.
func (s *Shell) WithPaths(p *Paths) Tool {
	c := *s
	c.paths = p
	return &c
}
