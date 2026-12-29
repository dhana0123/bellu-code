package term

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// LookPath finds a program; tests replace it.
var LookPath = exec.LookPath

// DefaultEditor is the editor used when neither $VISUAL nor $EDITOR is set:
// notepad on Windows, else the first of nano, vim and vi that is installed.
// It returns "" when none is.
func DefaultEditor(goos string) string {
	if goos == "windows" {
		return "notepad"
	}
	for _, e := range []string{"nano", "vim", "vi"} {
		if _, err := LookPath(e); err == nil {
			return e
		}
	}
	return ""
}

// HasEditor reports whether an editor can run: $VISUAL or $EDITOR is set, or
// a default editor is installed.
func HasEditor(getenv func(string) string, goos string) bool {
	return strings.TrimSpace(getenv("VISUAL")) != "" || strings.TrimSpace(getenv("EDITOR")) != "" || DefaultEditor(goos) != ""
}

// EditorCommand resolves $VISUAL, then $EDITOR, then a platform default, and returns a
// command that edits path. The command is not started, so a UI can hand it to its
// program's exec facility to suspend and resume the screen.
func EditorCommand(getenv func(string) string, goos, path string) (*exec.Cmd, error) {
	spec := strings.TrimSpace(getenv("VISUAL"))
	if spec == "" {
		spec = strings.TrimSpace(getenv("EDITOR"))
	}
	if spec == "" {
		spec = DefaultEditor(goos)
	}
	if spec == "" {
		spec = "vi"
	}
	fields := strings.Fields(spec)
	if len(fields) == 0 {
		return nil, fmt.Errorf("no editor configured")
	}
	cmd := exec.Command(fields[0], append(fields[1:], path)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd, nil
}

// EditText writes initial to a temp file, runs the editor through run, and returns the
// edited text. run is injectable so tests need no real editor.
func EditText(getenv func(string) string, goos, initial string, run func(*exec.Cmd) error) (string, error) {
	f, err := os.CreateTemp("", "bellu-edit-*.md")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	if _, err := f.WriteString(initial); err != nil {
		f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	cmd, err := EditorCommand(getenv, goos, f.Name())
	if err != nil {
		return "", err
	}
	if err := run(cmd); err != nil {
		return "", fmt.Errorf("editor: %w", err)
	}
	b, err := os.ReadFile(f.Name())
	if err != nil {
		return "", err
	}
	return string(b), nil
}
