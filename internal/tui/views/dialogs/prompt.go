package dialogs

import "strings"

// Prompt is a single-line text input dialog.
type Prompt struct {
	Title       string
	Placeholder string
	// Validate, when set, is run on enter. A non-nil error keeps the dialog open
	// and shows the message under the input.
	Validate func(string) error

	value []rune
	err   string
}

// NewPrompt creates a Prompt holding initial.
func NewPrompt(title, initial string) *Prompt {
	return &Prompt{Title: title, value: []rune(initial)}
}

// Value returns the current text.
func (p *Prompt) Value() string { return string(p.value) }

// Error returns the current validation message, "" when none.
func (p *Prompt) Error() string { return p.err }

// Key implements Dialog.
func (p *Prompt) Key(k Key) Result {
	switch {
	case k.Cancel():
		return Result{Done: true}
	case k.Is("enter"):
		v := p.Value()
		if p.Validate != nil {
			if err := p.Validate(v); err != nil {
				p.err = err.Error()
				return Result{}
			}
		}
		return Result{Done: true, Accepted: true, Value: v}
	case k.Is("backspace"):
		if n := len(p.value); n > 0 {
			p.value = p.value[:n-1]
		}
		p.err = ""
	case k.Is("ctrl+u"):
		p.value = nil
		p.err = ""
	case k.Text != "" && !k.Chord.Ctrl && !k.Chord.Alt:
		p.value = append(p.value, []rune(strings.ReplaceAll(k.Text, "\n", " "))...)
		p.err = ""
	}
	return Result{}
}

// Render implements Dialog.
func (p *Prompt) Render(w, h int) []string {
	line := "> " + p.Value()
	if len(p.value) == 0 && p.Placeholder != "" {
		line = "> " + p.Placeholder
	}
	body := []string{fit(line, w)}
	if p.err != "" {
		body = append(body, fit("  "+p.err, w))
	}
	return frame(p.Title, body, "enter confirm  esc cancel", w, h)
}
