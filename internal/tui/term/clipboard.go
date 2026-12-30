package term

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"
)

// ClipboardTimeout bounds one Copy call so a failure can be toasted within 1 s.
const ClipboardTimeout = 900 * time.Millisecond

// maxOSC52 is the largest base64 payload sent over OSC 52; larger text uses commands.
const maxOSC52 = 74994

// ErrClipboardUnavailable means neither OSC 52 nor any platform command could copy.
var ErrClipboardUnavailable = errors.New("clipboard unavailable")

// Runner runs a command with stdin text. Injectable for tests.
type Runner func(ctx context.Context, name string, args []string, stdin string) error

// ClipboardEnv holds everything Copy needs from the outside world.
type ClipboardEnv struct {
	Out      io.Writer           // terminal output for OSC 52
	Getenv   func(string) string // environment lookup
	GOOS     string              // runtime.GOOS
	LookPath func(string) (string, error)
	Run      Runner
}

// DefaultRunner executes the command with os/exec.
func DefaultRunner(ctx context.Context, name string, args []string, stdin string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = strings.NewReader(stdin)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return fmt.Errorf("%s: %w: %s", name, err, msg)
		}
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// OSC52Supported decides from $TERM and $TERM_PROGRAM whether OSC 52 is likely honored.
func OSC52Supported(getenv func(string) string) bool {
	t := getenv("TERM")
	if t == "" || t == "dumb" || t == "linux" {
		return false
	}
	// Over SSH the clipboard commands of the server cannot reach the user's
	// clipboard, and the variables that name the terminal (WT_SESSION,
	// TERM_PROGRAM) stay on the client, so OSC 52 is the only way.
	if getenv("SSH_CONNECTION") != "" || getenv("SSH_TTY") != "" || getenv("SSH_CLIENT") != "" {
		return true
	}
	// tmux and screen pass OSC 52 on to the outer terminal.
	if getenv("TMUX") != "" || strings.HasPrefix(t, "screen") || strings.HasPrefix(t, "tmux") {
		return true
	}
	switch getenv("TERM_PROGRAM") {
	case "iTerm.app", "WezTerm", "ghostty", "vscode", "kitty", "Alacritty", "foot":
		return true
	}
	for _, p := range []string{"xterm-kitty", "xterm-ghostty", "alacritty", "foot", "wezterm", "tmux"} {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return getenv("KITTY_WINDOW_ID") != "" || getenv("WT_SESSION") != ""
}

// OSC52 writes text to the clipboard through the terminal.
func OSC52(w io.Writer, text string) error {
	_, err := io.WriteString(w, "\x1b]52;c;"+base64.StdEncoding.EncodeToString([]byte(text))+"\a")
	return err
}

type clipCmd struct {
	name string
	args []string
}

func clipboardCommands(goos string, getenv func(string) string) []clipCmd {
	switch goos {
	case "darwin":
		return []clipCmd{{"pbcopy", nil}}
	case "windows":
		return []clipCmd{{"clip.exe", nil}}
	}
	var cmds []clipCmd
	if getenv("WAYLAND_DISPLAY") != "" {
		cmds = append(cmds, clipCmd{"wl-copy", nil})
	}
	cmds = append(cmds,
		clipCmd{"xclip", []string{"-selection", "clipboard"}},
		clipCmd{"xsel", []string{"--clipboard", "--input"}},
		clipCmd{"clip.exe", nil}, // WSL
	)
	return cmds
}

// Copy puts text on the clipboard: OSC 52 first when the terminal supports it, then the
// platform commands in order. It returns the method used. The error, if any, wraps
// ErrClipboardUnavailable and is meant for an error toast; the caller keeps the selection.
func Copy(env ClipboardEnv, text string) (method string, err error) {
	if env.Getenv == nil {
		env.Getenv = func(string) string { return "" }
	}
	if env.LookPath == nil {
		env.LookPath = exec.LookPath
	}
	if env.Run == nil {
		env.Run = DefaultRunner
	}
	if env.Out != nil && OSC52Supported(env.Getenv) && base64.StdEncoding.EncodedLen(len(text)) <= maxOSC52 {
		if werr := OSC52(env.Out, text); werr == nil {
			return "osc52", nil
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), ClipboardTimeout)
	defer cancel()
	var failures []string
	for _, c := range clipboardCommands(env.GOOS, env.Getenv) {
		if _, perr := env.LookPath(c.name); perr != nil {
			continue
		}
		rerr := env.Run(ctx, c.name, c.args, text)
		if rerr == nil {
			return c.name, nil
		}
		failures = append(failures, rerr.Error())
		if ctx.Err() != nil {
			break
		}
	}
	if len(failures) > 0 {
		return "", fmt.Errorf("%w: %s", ErrClipboardUnavailable, strings.Join(failures, "; "))
	}
	return "", fmt.Errorf("%w: no supported terminal or clipboard command found", ErrClipboardUnavailable)
}
