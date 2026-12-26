package term

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// ClipReadTimeout bounds one clipboard read command.
const ClipReadTimeout = 3 * time.Second

// maxClipBytes is the most output of a clipboard command that is kept.
const maxClipBytes = 64 << 20

// Errors of ReadClipboard and ReadClipboardImage.
var (
	// ErrNoClipboardImage means a clipboard command ran and the clipboard holds no PNG image.
	ErrNoClipboardImage = errors.New("the clipboard holds no image")
	// ErrNoClipboardReader means no platform command that reads the clipboard is installed.
	ErrNoClipboardReader = errors.New("no clipboard command found (wl-paste, xclip, pngpaste, osascript or powershell)")
)

var pngMagic = []byte("\x89PNG\r\n\x1a\n")

// OutRunner runs a command and returns its standard output. Injectable for tests.
type OutRunner func(ctx context.Context, name string, args []string) ([]byte, error)

// ClipReadEnv holds what the clipboard readers need from the outside world.
type ClipReadEnv struct {
	Getenv   func(string) string // environment lookup; nil means empty
	GOOS     string              // runtime.GOOS
	LookPath func(string) (string, error)
	Run      OutRunner
	// Timeout bounds each command; zero uses ClipReadTimeout.
	Timeout time.Duration
}

// DefaultOutRunner executes the command with os/exec and returns its stdout,
// at most 64 MiB. A failure carries the first line of stderr.
func DefaultOutRunner(ctx context.Context, name string, args []string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var out, errb bytes.Buffer
	cmd.Stdout = &limitedBuffer{b: &out, left: maxClipBytes}
	cmd.Stderr = &limitedBuffer{b: &errb, left: 4096}
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%s: timed out", name)
		}
		if msg, _, _ := strings.Cut(strings.TrimSpace(errb.String()), "\n"); msg != "" {
			return nil, fmt.Errorf("%s: %w: %s", name, err, msg)
		}
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return out.Bytes(), nil
}

// limitedBuffer drops bytes past its limit instead of failing the command.
type limitedBuffer struct {
	b    *bytes.Buffer
	left int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if n > l.left {
		p = p[:l.left]
	}
	l.left -= len(p)
	l.b.Write(p)
	return n, nil
}

func (e ClipReadEnv) norm() ClipReadEnv {
	if e.Getenv == nil {
		e.Getenv = func(string) string { return "" }
	}
	if e.LookPath == nil {
		e.LookPath = exec.LookPath
	}
	if e.Run == nil {
		e.Run = DefaultOutRunner
	}
	if e.Timeout <= 0 {
		e.Timeout = ClipReadTimeout
	}
	return e
}

// ClipImageName is the upload name of a clipboard image: clipboard-<timestamp>.png.
func ClipImageName(now time.Time) string {
	return "clipboard-" + strconv.FormatInt(now.Unix(), 10) + ".png"
}

// powerShellImage prints the clipboard image as base64 PNG, or exits with 3
// when the clipboard holds none.
const powerShellImage = `Add-Type -AssemblyName System.Windows.Forms; Add-Type -AssemblyName System.Drawing; ` +
	`$i=[System.Windows.Forms.Clipboard]::GetImage(); if($i -eq $null){exit 3}; ` +
	`$m=New-Object System.IO.MemoryStream; $i.Save($m,[System.Drawing.Imaging.ImageFormat]::Png); ` +
	`[Console]::Out.Write([Convert]::ToBase64String($m.ToArray()))`

type readCmd struct {
	name string
	args []string
	// decode turns the command output into the PNG bytes or the text.
	decode func([]byte) ([]byte, error)
}

func rawPNG(b []byte) ([]byte, error) { return b, nil }

func base64PNG(b []byte) ([]byte, error) {
	return base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
}

// osascriptPNG decodes «data PNGf<hex>», the way osascript prints the clipboard as PNG.
func osascriptPNG(b []byte) ([]byte, error) {
	s := strings.TrimSpace(string(b))
	i := strings.Index(s, "PNGf")
	if i < 0 {
		return nil, ErrNoClipboardImage
	}
	s = strings.TrimSuffix(s[i+4:], "»")
	return hex.DecodeString(s)
}

func imageCommands(goos string, getenv func(string) string) []readCmd {
	ps := func(name string) readCmd {
		return readCmd{name, []string{"-NoProfile", "-NonInteractive", "-Command", powerShellImage}, base64PNG}
	}
	switch goos {
	case "darwin":
		return []readCmd{
			{"pngpaste", []string{"-"}, rawPNG},
			{"osascript", []string{"-e", "the clipboard as «class PNGf»"}, osascriptPNG},
		}
	case "windows":
		return []readCmd{ps("powershell"), ps("pwsh")}
	}
	var cmds []readCmd
	if getenv("WAYLAND_DISPLAY") != "" {
		cmds = append(cmds, readCmd{"wl-paste", []string{"--type", "image/png"}, rawPNG})
	}
	cmds = append(cmds,
		readCmd{"xclip", []string{"-selection", "clipboard", "-t", "image/png", "-o"}, rawPNG},
		ps("powershell.exe"), // WSL
	)
	return cmds
}

func textCommands(goos string, getenv func(string) string) []readCmd {
	plain := func(b []byte) ([]byte, error) { return b, nil }
	switch goos {
	case "darwin":
		return []readCmd{{"pbpaste", nil, plain}}
	case "windows":
		return []readCmd{
			{"powershell", []string{"-NoProfile", "-NonInteractive", "-Command", "Get-Clipboard -Raw"}, plain},
			{"pwsh", []string{"-NoProfile", "-NonInteractive", "-Command", "Get-Clipboard -Raw"}, plain},
		}
	}
	var cmds []readCmd
	if getenv("WAYLAND_DISPLAY") != "" {
		cmds = append(cmds, readCmd{"wl-paste", []string{"--no-newline", "--type", "text"}, plain})
	}
	cmds = append(cmds,
		readCmd{"xclip", []string{"-selection", "clipboard", "-t", "UTF8_STRING", "-o"}, plain},
		readCmd{"xsel", []string{"--clipboard", "--output"}, plain},
		readCmd{"powershell.exe", []string{"-NoProfile", "-NonInteractive", "-Command", "Get-Clipboard -Raw"}, plain}, // WSL
	)
	return cmds
}

// ReadClipboardImage reads a PNG image from the clipboard with the first
// platform command that returns one. It returns ErrNoClipboardReader when no
// command is installed and ErrNoClipboardImage when the commands that ran found
// no image. Other failures are joined into the error.
func ReadClipboardImage(env ClipReadEnv) ([]byte, error) {
	env = env.norm()
	ctx, cancel := context.WithTimeout(context.Background(), env.Timeout)
	defer cancel()
	var failures []string
	ran := false
	for _, c := range imageCommands(env.GOOS, env.Getenv) {
		if _, err := env.LookPath(c.name); err != nil {
			continue
		}
		ran = true
		out, err := env.Run(ctx, c.name, c.args)
		if err != nil {
			failures = append(failures, err.Error())
			if ctx.Err() != nil {
				break
			}
			continue
		}
		png, err := c.decode(out)
		if err != nil || !bytes.HasPrefix(png, pngMagic) {
			continue // this command saw no PNG
		}
		return png, nil
	}
	switch {
	case !ran:
		return nil, ErrNoClipboardReader
	case len(failures) > 0 && ctx.Err() != nil:
		return nil, fmt.Errorf("reading the clipboard image: %s", strings.Join(failures, "; "))
	}
	return nil, ErrNoClipboardImage
}

// ReadClipboardText reads text from the clipboard. It returns "" and no error
// when the clipboard holds no text (for example an image). It returns
// ErrNoClipboardReader when no command is installed.
func ReadClipboardText(env ClipReadEnv) (string, error) {
	env = env.norm()
	ctx, cancel := context.WithTimeout(context.Background(), env.Timeout)
	defer cancel()
	ran := false
	for _, c := range textCommands(env.GOOS, env.Getenv) {
		if _, err := env.LookPath(c.name); err != nil {
			continue
		}
		ran = true
		out, err := env.Run(ctx, c.name, c.args)
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			continue // an image-only clipboard makes most tools fail
		}
		if len(out) == 0 || bytes.IndexByte(out, 0) >= 0 || !utf8.Valid(out) {
			continue // empty or binary
		}
		return strings.TrimPrefix(string(out), "\ufeff"), nil
	}
	if !ran {
		return "", ErrNoClipboardReader
	}
	return "", nil
}

// Clip is what the clipboard holds: text, or an image when there is no text.
type Clip struct {
	Text  string
	Image []byte // PNG
}

// ReadClipboard returns the clipboard text, or the clipboard image when the
// clipboard holds no text (Requirement 21.44). The error is ErrNoClipboardReader
// when no platform command exists and ErrNoClipboardImage when the clipboard is
// empty.
func ReadClipboard(env ClipReadEnv) (Clip, error) {
	text, terr := ReadClipboardText(env)
	if terr == nil && strings.TrimSpace(text) != "" {
		return Clip{Text: text}, nil
	}
	img, err := ReadClipboardImage(env)
	if err != nil {
		if terr != nil && errors.Is(err, ErrNoClipboardReader) {
			return Clip{}, terr
		}
		return Clip{}, err
	}
	return Clip{Image: img}, nil
}
