package composer

import (
	"errors"
	"os/exec"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/term"
)

// ErrNoEditor is returned when EDITOR is unset or empty.
var ErrNoEditor = errors.New("no editor found; set EDITOR or install nano or vim")

// Editor opens the input in an external program.
type Editor struct {
	Getenv func(string) string
	GOOS   string
	// Run starts the command and waits, suspending the TUI (tea.ExecProcess in the UI).
	Run func(*exec.Cmd) error
}

// Edit hands the input text to the editor and loads the saved result. Attachment chips
// are kept at the end. On any error the input is left unchanged.
func (e Editor) Edit(in *Input) error {
	if strings.TrimSpace(e.Getenv("EDITOR")) == "" && term.DefaultEditor(e.GOOS) == "" {
		return ErrNoEditor
	}
	getenv := func(k string) string {
		if k == "VISUAL" {
			return ""
		}
		return e.Getenv(k)
	}
	out, err := term.EditText(getenv, e.GOOS, in.Expand(), e.Run)
	if err != nil {
		return err
	}
	return ApplyEdited(in, out)
}

// ApplyEdited loads the text an external editor saved into in. One trailing
// line break is dropped and attachment chips are kept at the end.
func ApplyEdited(in *Input, out string) error {
	out = strings.TrimSuffix(out, "\n")
	var keep []Chip
	for _, c := range in.Chips() {
		if c.Kind == ChipAttachment {
			keep = append(keep, c)
		}
	}
	in.SetText(out)
	for _, c := range keep {
		if err := in.InsertChip(c); err != nil {
			return err
		}
	}
	return nil
}
