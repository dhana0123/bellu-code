package term

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// EditorCommand resolves $VISUAL, then $EDITOR, then a platform default, and returns a
// command that edits path. The command is not started, so a UI can hand it to its
// program's exec facility to suspend and resume the screen.
func EditorCommand(getenv func(string) string, goos, path string) (*exec.Cmd, error) {
	spec := strings.TrimSpace(getenv("VISUAL"))
	if spec == "" {
		spec = strings.TrimSpace(getenv("EDITOR"))
	}
	if spec == "" {
		if goos == "windows" {
			spec = "notepad"
		} else {
			spec = "vi"
		}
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
