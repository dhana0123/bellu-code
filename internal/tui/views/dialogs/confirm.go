package dialogs

import "strings"

// Confirm asks a yes or no question. The default choice is No so that a stray
// enter never confirms a destructive action.
type Confirm struct {
	Title   string
	Message string

	yes bool
}

// NewConfirm creates a Confirm with No selected.
func NewConfirm(title, message string) *Confirm { return &Confirm{Title: title, Message: message} }

// Yes reports whether Yes is selected.
func (c *Confirm) Yes() bool { return c.yes }

// Key implements Dialog.
func (c *Confirm) Key(k Key) Result {
	switch {
	case k.Cancel(), k.Text == "n", k.Text == "N":
		return Result{Done: true, Value: false}
	case k.Text == "y", k.Text == "Y":
		return Result{Done: true, Accepted: true, Value: true}
	case k.Is("enter"):
		return Result{Done: true, Accepted: c.yes, Value: c.yes}
	case k.Is("left"), k.Is("right"), k.Is("tab"), k.Is("shift+tab"), k.Is("h"), k.Is("l"):
		c.yes = !c.yes
	}
	return Result{}
}

// Mouse implements MouseHandler: a click on the left half of the button row
// chooses Yes, on the right half No.
func (c *Confirm) Mouse(m Mouse) Result {
	if m.Wheel != 0 || m.Y != 1+len(strings.Split(c.Message, "\n")) {
		return Result{}
	}
	c.yes = m.X < 8
	return Result{Done: true, Accepted: c.yes, Value: c.yes}
}

// Render implements Dialog.
func (c *Confirm) Render(w, h int) []string {
	var body []string
	for _, l := range strings.Split(c.Message, "\n") {
		body = append(body, fit(l, w))
	}
	yes, no := "  Yes  ", "  No  "
	if c.yes {
		yes = selected(yes, len([]rune(yes)))
	} else {
		no = selected(no, len([]rune(no)))
	}
	body = append(body, yes+" "+no)
	return frame(c.Title, body, "y yes  n no  esc cancel", w, h)
}
