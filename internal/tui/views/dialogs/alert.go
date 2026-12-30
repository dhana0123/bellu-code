package dialogs

import "strings"

// Alert shows a message until the user dismisses it with enter or esc.
type Alert struct {
	Title   string
	Message string
}

// NewAlert creates an Alert.
func NewAlert(title, message string) *Alert { return &Alert{Title: title, Message: message} }

// Key implements Dialog.
func (a *Alert) Key(k Key) Result {
	if k.Cancel() || k.Is("enter") || k.Is("space") {
		return Result{Done: true, Accepted: true}
	}
	return Result{}
}

// Mouse implements MouseHandler: any click dismisses the alert.
func (a *Alert) Mouse(m Mouse) Result {
	if m.Wheel == 0 {
		return Result{Done: true, Accepted: true}
	}
	return Result{}
}

// Render implements Dialog.
func (a *Alert) Render(w, h int) []string {
	var body []string
	for _, l := range strings.Split(a.Message, "\n") {
		body = append(body, fit(l, w))
	}
	return frame(a.Title, body, "enter close", w, h)
}
