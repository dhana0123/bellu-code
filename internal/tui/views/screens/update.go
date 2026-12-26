package screens

import (
	"bufio"
	"context"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// UpdateState is the state of the Update dialog (Requirement 21.116).
type UpdateState string

// Update dialog states.
const (
	UpdateChecking   UpdateState = "checking"
	UpdateAvailable  UpdateState = "available"
	UpdateCurrent    UpdateState = "current"
	UpdateInstalling UpdateState = "installing"
	UpdateInstalled  UpdateState = "installed"
	UpdateFailed     UpdateState = "failed"
)

// FailedTailLines is the number of output lines the failed state shows.
const FailedTailLines = 10

// Messages between the update effects and the dialog. They embed dialogs.Msg,
// so the app routes them to the open dialogs.
type (
	// UpdateChecked is the result of EffUpdateCheck. Err is set when the check
	// failed or its answer could not be read.
	UpdateChecked struct {
		dialogs.Msg
		Installed, Latest string
		Available         bool
		Err               string
	}
	// UpdateLine is one output line of `bellu update`.
	UpdateLine struct {
		dialogs.Msg
		Line string
	}
	// UpdateExited reports the end of `bellu update`.
	UpdateExited struct {
		dialogs.Msg
		Code int
		Err  string
	}
	// UpdateStartFailed reports that the child process could not start.
	UpdateStartFailed struct {
		dialogs.Msg
		Err string
	}
)

// Values reported in the dialog result.
type (
	// UpdateRestart asks the app to exit and print the resume line.
	UpdateRestart struct{}
	// UpdateSkip asks the app to hide the update banner for the process.
	UpdateSkip struct{}
)

var (
	reAvailable = regexp.MustCompile(`update available: installed (\S+), latest (\S+)`)
	reCurrent   = regexp.MustCompile(`up to date \((\S+)\)`)
)

// ParseCheck reads the output of `bellu update check`. ok is false when the
// output has neither form.
func ParseCheck(out string) (installed, latest string, available, ok bool) {
	if m := reAvailable.FindStringSubmatch(out); m != nil {
		return m[1], m[2], true, true
	}
	if m := reCurrent.FindStringSubmatch(out); m != nil {
		return m[1], m[1], false, true
	}
	return "", "", false, false
}

// Update is the Update dialog. It shows the installed and the latest version
// and walks through the states. The app runs the effects it emits.
type Update struct {
	emitter
	state     UpdateState
	installed string
	latest    string
	lines     []string
	err       string
	p         Painter
	animate   bool
	started   time.Time
	now       func() time.Time
}

// NewUpdate creates the dialog. latest comes from the update banner state and
// is empty when the TUI knows no newer version; the dialog then asks for a
// check. A latest equal to installed counts as current.
func NewUpdate(installed, latest string, p Painter, animate bool, now func() time.Time) *Update {
	if now == nil {
		now = time.Now
	}
	u := &Update{installed: installed, latest: latest, p: p, animate: animate, now: now, started: now()}
	switch {
	case latest != "" && latest != installed:
		u.state = UpdateAvailable
	case latest != "":
		u.state = UpdateCurrent
	default:
		u.state = UpdateChecking
	}
	if u.state == UpdateChecking || installed == "" {
		// The check also tells the installed version of this executable.
		u.effect(EffUpdateCheck)
	}
	return u
}

// State returns the current state.
func (u *Update) State() UpdateState { return u.state }

// Lines returns the output lines collected so far.
func (u *Update) Lines() []string { return append([]string(nil), u.lines...) }

func (u *Update) install() {
	u.state, u.lines, u.err = UpdateInstalling, nil, ""
	u.effect(EffUpdateStart)
}

// Key implements dialogs.Dialog.
func (u *Update) Key(k dialogs.Key) dialogs.Result {
	if k.Cancel() && u.state != UpdateInstalling {
		return dialogs.Result{Done: true}
	}
	switch u.state {
	case UpdateAvailable:
		if k.Is("enter") || k.Is("u") {
			u.install()
		}
	case UpdateFailed:
		if k.Is("enter") || k.Is("r") {
			if u.latest != "" && u.latest != u.installed {
				u.install()
			} else {
				u.state = UpdateChecking
				u.effect(EffUpdateCheck)
			}
		}
	case UpdateInstalled:
		switch {
		case k.Is("enter") || k.Is("r"):
			return dialogs.Result{Done: true, Accepted: true, Value: UpdateRestart{}}
		case k.Is("s"):
			return dialogs.Result{Done: true, Accepted: true, Value: UpdateSkip{}}
		}
	case UpdateCurrent:
		if k.Is("enter") {
			return dialogs.Result{Done: true}
		}
	}
	return dialogs.Result{}
}

// Update implements dialogs.Updater.
func (u *Update) Update(msg any) dialogs.Result {
	switch v := msg.(type) {
	case UpdateChecked:
		if v.Err != "" {
			if u.state == UpdateChecking {
				u.state, u.err = UpdateFailed, v.Err
			}
			break
		}
		if u.installed == "" {
			u.installed = v.Installed
		}
		if u.state == UpdateChecking {
			if v.Available {
				u.latest, u.state = v.Latest, UpdateAvailable
			} else {
				u.latest, u.state = u.installed, UpdateCurrent
			}
		}
	case UpdateLine:
		u.lines = append(u.lines, v.Line)
		if u.state == UpdateInstalling {
			u.effect(EffUpdateNext)
		}
	case UpdateStartFailed:
		u.state, u.err = UpdateFailed, v.Err
	case UpdateExited:
		if v.Code == 0 && v.Err == "" {
			u.state = UpdateInstalled
		} else {
			u.state, u.err = UpdateFailed, v.Err
		}
	}
	return dialogs.Result{}
}

// Render implements dialogs.Dialog.
func (u *Update) Render(w, h int) []string {
	rows := []string{u.p.Paint("primary", Name+" update"), ""}
	rows = append(rows, "Installed version: "+orDash(u.installed))
	rows = append(rows, "Latest version:    "+orDash(u.latest))
	rows = append(rows, "")
	hint := "esc close"
	switch u.state {
	case UpdateChecking:
		rows = append(rows, u.p.Paint("text-weak", SpinnerGlyph(u.now().Sub(u.started), u.animate)+" checking"))
	case UpdateAvailable:
		rows = append(rows, u.p.Paint("success", "available"), "")
		hint = "enter Update   esc close"
	case UpdateCurrent:
		rows = append(rows, u.p.Paint("success", "current: Bellu Code is up to date"))
	case UpdateInstalling:
		el := u.now().Sub(u.started)
		rows = append(rows, u.p.Shimmer(SpinnerGlyph(el, u.animate)+" installing", el, u.animate))
		for _, l := range lastLines(u.lines, max(h-len(rows)-2, 1)) {
			rows = append(rows, l)
		}
		hint = ""
	case UpdateInstalled:
		rows = append(rows, u.p.Paint("success", "installed"))
		for _, l := range lastLines(u.lines, max(h-len(rows)-3, 1)) {
			rows = append(rows, u.p.Paint("text-weak", l))
		}
		hint = "enter Restart   s Skip   esc close"
	case UpdateFailed:
		rows = append(rows, u.p.Paint("error", "failed"))
		tail := lastLines(u.lines, FailedTailLines)
		if len(tail) == 0 {
			tail = nonEmpty(u.err)
		}
		for _, l := range tail {
			rows = append(rows, u.p.Paint("error", l))
		}
		hint = "enter Retry   esc close"
	}
	if len(rows) > h-1 && h > 0 {
		rows = rows[:h-1]
	}
	for len(rows) < h-1 {
		rows = append(rows, "")
	}
	rows = append(rows, u.p.Paint("text-weak", hint))
	for i := range rows {
		rows[i] = fit(rows[i], w)
	}
	return rows
}

func nonEmpty(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return []string{s}
}

func orDash(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

// ---- the child process ----

// Proc is a running child process whose stdout and stderr arrive as lines.
type Proc interface {
	// Lines yields the output lines and is closed when the output ends.
	Lines() <-chan string
	// Wait returns the exit status after Lines closed. A non-nil error with
	// code -1 means the process could not run.
	Wait() (code int, err error)
}

// Exec starts the TUI executable with args. Tests inject a fake.
type Exec func(ctx context.Context, args ...string) (Proc, error)

// ExecSelf runs os.Executable() with args and merges stdout and stderr into
// one stream of lines.
func ExecSelf(ctx context.Context, args ...string) (Proc, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return execProc(ctx, exe, args...)
}

type osProc struct {
	cmd   *exec.Cmd
	lines chan string
	done  chan struct{}
}

func execProc(ctx context.Context, name string, args ...string) (Proc, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &osProc{cmd: cmd, lines: make(chan string, 64), done: make(chan struct{})}
	go func() {
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for sc.Scan() {
			p.lines <- strings.TrimRight(sc.Text(), "\r")
		}
		close(p.lines)
	}()
	go func() {
		_ = cmd.Wait()
		_ = pw.Close()
		close(p.done)
	}()
	return p, nil
}

func (p *osProc) Lines() <-chan string { return p.lines }

func (p *osProc) Wait() (int, error) {
	<-p.done
	if p.cmd.ProcessState == nil {
		return -1, io.ErrUnexpectedEOF
	}
	return p.cmd.ProcessState.ExitCode(), nil
}
