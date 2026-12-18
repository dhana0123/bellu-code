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
)

const (
	// ShellName is the tool name the model calls.
	ShellName = "shell"
	// ShellDefaultTimeout applies when a call sets no timeout.
	ShellDefaultTimeout = 2 * time.Minute
	// shellKillGrace is how long a command gets between SIGTERM and SIGKILL.
	shellKillGrace = time.Second
	// shellMaxOutput caps the output returned to the model; the tail is kept.
	shellMaxOutput = 50 * 1024
)

// ShellInput is the input of the shell tool.
type ShellInput struct {
	Command string `json:"command"`
	Workdir string `json:"workdir,omitempty"`
	// Timeout is in milliseconds; 0 disables the timeout.
	Timeout *int64 `json:"timeout,omitempty"`
}

// Shell runs a command in its own process group.
type Shell struct {
	paths *Paths
	// Env is added to the environment of every command (KEY=VALUE).
	Env []string
	// Hooks fires shell.before for every command; its handlers may change
	// the working folder and the added environment. Nil fires nothing.
	Hooks *hook.Runner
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
		fmt.Sprintf("An optional timeout in milliseconds applies (default %d, 0 disables it).", ShellDefaultTimeout.Milliseconds()),
		"When avoiding `cd`, set workdir instead.",
	}, " ")
}

func (*Shell) InputSchema() *jsonschema.Schema {
	zero := 0.0
	return &jsonschema.Schema{
		Type: "object",
		Properties: map[string]*jsonschema.Schema{
			"command": {Type: "string", Description: "Shell command string to execute"},
			"workdir": {Type: "string", Description: "Working directory to run the command in. Defaults to the project root."},
			"timeout": {Type: "integer", Minimum: &zero, Description: "Timeout in milliseconds. 0 disables the timeout."},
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

	timeout := ShellDefaultTimeout
	if in.Timeout != nil {
		timeout = time.Duration(*in.Timeout) * time.Millisecond
	}
	runCtx := ctx
	if timeout > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	sh := selectShell()
	cmd := exec.CommandContext(runCtx, sh.path, append(append([]string{}, sh.args...), in.Command)...)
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
	cmd.Stdout = w
	cmd.Stderr = w
	configureProcess(cmd)
	// Descendants that keep the pipe open must not hold Wait forever.
	cmd.WaitDelay = shellKillGrace + time.Second

	err := cmd.Run()
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	text, truncated := out.result()
	meta := map[string]any{"truncated": truncated}
	if runCtx.Err() != nil {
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
