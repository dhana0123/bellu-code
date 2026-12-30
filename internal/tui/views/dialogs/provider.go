package dialogs

import (
	"strings"
)

// Special IDs of the provider list.
const (
	// LoginItemID is the list entry that starts the Bellu sign-in flow, which
	// shows a URL and a code and waits for the Core to report completion.
	LoginItemID = "\x00login"
	// RetryLoadID is the list entry that loads the provider list again.
	RetryLoadID = "\x00retry"
	errItemID   = "\x00error"
)

// ProviderItem is one provider of the Core provider list.
type ProviderItem struct {
	ID        string
	Name      string
	Connected bool
}

// NewProviderList builds the provider connection list: every provider with a
// connected or not connected mark, plus the sign-in entry (Requirement 11.2).
// When loadErr is not empty the provider list could not be loaded; the list
// then shows that error and an entry that retries.
func NewProviderList(items []ProviderItem, loadErr string) *Select {
	var rows []Item
	if loadErr != "" {
		rows = append(rows,
			Item{ID: errItemID, Title: "! " + loadErr, Disabled: true},
			Item{ID: RetryLoadID, Title: "Retry loading providers"})
	}
	for _, p := range items {
		mark, hint := "○ ", "not connected"
		if p.Connected {
			mark, hint = "● ", "connected"
		}
		name := p.Name
		if name == "" {
			name = p.ID
		}
		rows = append(rows, Item{ID: p.ID, Title: mark + name, Hint: hint})
	}
	rows = append(rows, Item{ID: LoginItemID, Title: "Sign in to Bellu (URL and code)", Hint: "login"})
	s := NewSelect("Connect a provider", rows)
	s.Empty = "No providers"
	if loadErr != "" {
		s.SetCursor(1)
	}
	return s
}

// SecretPrompt is a single-line input for a credential. The typed characters
// are never shown: each one appears as a bullet (Requirement 11.3, 11.12).
// On enter Submit stores the credential. When Submit fails the dialog stays
// open with the input intact and shows the failure, so that a Core that is
// unreachable costs the user nothing (Requirement 11.8).
type SecretPrompt struct {
	Title string
	// Submit sends the credential to the Core. Its error text is redacted
	// before it is shown.
	Submit func(secret string) error

	value []rune
	err   string
}

// NewSecretPrompt creates an empty SecretPrompt.
func NewSecretPrompt(title string, submit func(string) error) *SecretPrompt {
	return &SecretPrompt{Title: title, Submit: submit}
}

// Length returns the number of characters typed.
func (p *SecretPrompt) Length() int { return len(p.value) }

// Error returns the failure line, "" when none.
func (p *SecretPrompt) Error() string { return p.err }

// Key implements Dialog.
func (p *SecretPrompt) Key(k Key) Result {
	switch {
	case k.Cancel():
		p.value = nil
		return Result{Done: true}
	case k.Is("enter"):
		secret := strings.TrimSpace(string(p.value))
		if secret == "" {
			p.err = "a credential is required"
			return Result{}
		}
		RememberSecret(secret)
		if p.Submit != nil {
			if err := p.Submit(secret); err != nil {
				p.err = ErrText("Could not save the credential", err, secret)
				return Result{}
			}
		}
		p.value = nil
		return Result{Done: true, Accepted: true}
	case k.Is("backspace"):
		if n := len(p.value); n > 0 {
			p.value = p.value[:n-1]
		}
		p.err = ""
	case k.Is("ctrl+u"):
		p.value = nil
		p.err = ""
	case k.Text != "" && !k.Chord.Ctrl && !k.Chord.Alt:
		p.value = append(p.value, []rune(strings.NewReplacer("\n", "", "\r", "").Replace(k.Text))...)
		p.err = ""
	}
	return Result{}
}

// Render implements Dialog.
func (p *SecretPrompt) Render(w, h int) []string {
	n := len(p.value)
	if max := w - 2; n > max && max > 0 {
		n = max
	}
	body := []string{fit("> "+strings.Repeat(Bullet, n), w)}
	if p.err != "" {
		for _, l := range wrap("! "+p.err, w) {
			body = append(body, fit(l, w))
		}
	}
	return frame(p.Title, body, "enter save  esc cancel", w, h)
}

// wrap breaks s into lines of at most w characters. It breaks inside words,
// so that a long URL stays complete and copyable across lines.
func wrap(s string, w int) []string {
	if w <= 0 {
		return nil
	}
	var out []string
	for _, para := range strings.Split(s, "\n") {
		r := []rune(para)
		if len(r) == 0 {
			out = append(out, "")
		}
		for len(r) > 0 {
			n := w
			if len(r) < n {
				n = len(r)
			}
			out = append(out, string(r[:n]))
			r = r[n:]
		}
	}
	return out
}

// LoginPrompt shows the URL and code of a running login and waits for the
// poller to finish it (Requirement 11.5). Esc asks the poller to stop; the
// dialog stays on screen until the poller reports the outcome and the app
// closes it.
type LoginPrompt struct {
	Title string
	URL   string
	Code  string
	// Cancel is called once when the user cancels.
	Cancel func()
	// Open opens the address in the browser again (enter or o); Copy puts it
	// on the clipboard (c). Each returns the note shown under the code. Nil
	// leaves the key out.
	Open, Copy func() string
	// Note says what happened to the address: opened in the browser or
	// copied to the clipboard.
	Note string

	cancelled bool
}

// Cancelled reports whether the user asked to stop the login.
func (l *LoginPrompt) Cancelled() bool { return l.cancelled }

// Key implements Dialog. Every key is consumed; esc cancels, enter or o opens
// the browser and c copies the address.
func (l *LoginPrompt) Key(k Key) Result {
	switch {
	case l.cancelled:
	case k.Cancel():
		l.cancelled = true
		if l.Cancel != nil {
			l.Cancel()
		}
	case (k.Is("enter") || k.Text == "o") && l.Open != nil:
		l.Note = l.Open()
	case k.Text == "c" && l.Copy != nil:
		l.Note = l.Copy()
	}
	return Result{}
}

// Render implements Dialog.
func (l *LoginPrompt) Render(w, h int) []string {
	var body []string
	body = append(body, fit("Open this address in a browser:", w))
	for _, line := range wrap(l.URL, w) {
		body = append(body, fit(line, w))
	}
	if l.Code != "" {
		body = append(body, fit("", w), fit("Enter this code: "+l.Code, w))
	}
	if l.Note != "" {
		body = append(body, fit("", w))
		for _, line := range wrap(l.Note, w) {
			body = append(body, fit(line, w))
		}
	}
	status := "Waiting for you to finish signing in..."
	var keys []string
	if l.Open != nil {
		keys = append(keys, "enter open")
	}
	if l.Copy != nil {
		keys = append(keys, "c copy")
	}
	hint := strings.Join(append(keys, "esc cancel"), "  ")
	if l.cancelled {
		status, hint = "Cancelling...", ""
	}
	body = append(body, fit("", w), fit(status, w))
	return frame(l.Title, body, hint, w, h)
}

// LoginFailed reports a login that failed, was cancelled, timed out or could
// not start, and offers a retry (Requirements 11.7, 11.8). Enter or r retries;
// esc closes it.
type LoginFailed struct {
	Title  string
	Reason string
}

// Key implements Dialog.
func (l *LoginFailed) Key(k Key) Result {
	switch {
	case k.Cancel():
		return Result{Done: true}
	case k.Is("enter"), k.Text == "r", k.Text == "R":
		return Result{Done: true, Accepted: true, Value: "retry"}
	}
	return Result{}
}

// Render implements Dialog.
func (l *LoginFailed) Render(w, h int) []string {
	var body []string
	for _, line := range wrap(l.Reason, w) {
		body = append(body, fit(line, w))
	}
	body = append(body, fit("", w), fit("The provider is not connected.", w))
	return frame(l.Title, body, "enter retry  esc close", w, h)
}
