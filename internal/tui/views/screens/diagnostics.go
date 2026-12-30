package screens

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// Failure is one failed Core request of a panel, page or Route_Screen
// (Requirement 21.114).
type Failure struct {
	// Method and Path name the failed request, for example GET /api/config.
	Method, Path string
	// Status is the HTTP status; 0 when the Core did not answer.
	Status int
	// Message is the Core error message.
	Message string
	// CoreVersion is the version the Core reported.
	CoreVersion string
	At          time.Time
	// Retry is the effect that repeats the load; the zero value means the
	// owner cannot retry it.
	Retry *store.Effect
}

// FailureFromError builds a Failure from an error of the API client. The
// message is redacted.
func FailureFromError(method, path string, err error, coreVersion string, at time.Time) Failure {
	f := Failure{Method: method, Path: path, CoreVersion: coreVersion, At: at}
	var ae *api.APIError
	if errors.As(err, &ae) {
		f.Status = ae.Status
		f.Message = ae.Message
		if f.Message == "" {
			f.Message = ae.Error()
		}
	} else if err != nil {
		f.Message = err.Error()
	}
	f.Message = dialogs.Redact(f.Message)
	return f
}

// Lines returns the listed values of the failure, one per line.
func (f Failure) Lines() []string {
	status := "no answer"
	if f.Status > 0 {
		status = fmt.Sprintf("%d", f.Status)
	}
	req := strings.TrimSpace(f.Method + " " + f.Path)
	if req == "" {
		req = "unknown"
	}
	ver := f.CoreVersion
	if ver == "" {
		ver = "unknown"
	}
	return []string{
		"Request:      " + req,
		"HTTP status:  " + status,
		"Error:        " + f.Message,
		"Core version: " + ver,
		"Time:         " + f.At.UTC().Format("2006-01-02 15:04:05 MST"),
	}
}

// ParseRequestLine splits a request line `METHOD path status` (or `METHOD path
// no answer`, as api.RequestLine writes it) into its parts. ok is false for an
// empty or malformed line.
func ParseRequestLine(line string) (method, path string, status int, ok bool) {
	parts := strings.Fields(line)
	if len(parts) < 3 {
		return "", "", 0, false
	}
	switch rest := strings.Join(parts[2:], " "); rest {
	case "no answer":
	default:
		n, err := strconv.Atoi(rest)
		if err != nil {
			return "", "", 0, false
		}
		status = n
	}
	return parts[0], parts[1], status, true
}

// DiagnosticsText is the plain text of `Copy diagnostics`. It contains no
// credential value: every line passes through the redaction.
func DiagnosticsText(list []Failure) string {
	var b strings.Builder
	for i, f := range list {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(strings.Join(f.Lines(), "\n"))
		b.WriteString("\n")
	}
	return dialogs.Redact(b.String())
}

// DiagnosticsRetry is the Value of the result when the user picks Retry.
type DiagnosticsRetry struct{}

// Diagnostics is the Diagnostics_Screen dialog: the failed requests, newest
// first, with `Retry` (key r) and `Copy diagnostics` (key c).
type Diagnostics struct {
	emitter
	list []Failure
	p    Painter
}

// NewDiagnostics creates the dialog for the failures, oldest first.
func NewDiagnostics(failures []Failure, p Painter) *Diagnostics {
	return &Diagnostics{list: append([]Failure(nil), failures...), p: p}
}

// Key implements dialogs.Dialog.
func (d *Diagnostics) Key(k dialogs.Key) dialogs.Result {
	switch {
	case k.Cancel():
		return dialogs.Result{Done: true}
	case k.Is("c"):
		if len(d.list) > 0 {
			d.effect(EffCopy, "text", DiagnosticsText(d.newestFirst()), "label", "Copied")
		}
	case k.Is("r"), k.Is("enter"):
		return dialogs.Result{Done: true, Accepted: true, Value: DiagnosticsRetry{}}
	}
	return dialogs.Result{}
}

func (d *Diagnostics) newestFirst() []Failure {
	out := make([]Failure, len(d.list))
	for i, f := range d.list {
		out[len(d.list)-1-i] = f
	}
	return out
}

// Render implements dialogs.Dialog.
func (d *Diagnostics) Render(w, h int) []string {
	rows := []string{d.p.Paint("primary", "Diagnostics")}
	if len(d.list) == 0 {
		rows = append(rows, d.p.Paint("text-weak", "No request has failed."))
	}
	for i, f := range d.newestFirst() {
		if i > 0 {
			rows = append(rows, "")
		}
		lines := f.Lines()
		for j, l := range lines {
			if j == 2 {
				l = d.p.Paint("error", l)
			}
			rows = append(rows, l)
		}
	}
	hint := d.p.Paint("text-weak", "r Retry   c Copy diagnostics   esc close")
	if len(rows) > h-1 {
		rows = rows[:max(h-1, 0)]
	}
	for len(rows) < h-1 {
		rows = append(rows, "")
	}
	rows = append(rows, hint)
	for i := range rows {
		rows[i] = fit(rows[i], w)
	}
	return rows
}

var (
	_ dialogs.Dialog  = (*Diagnostics)(nil)
	_ dialogs.Emitter = (*Diagnostics)(nil)
)
