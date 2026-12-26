package dialogs

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// KindShellOutput is the dialog kind of the Shell_Output_Dialog (Requirement
// 21.70). Args: id (the shell), command (shown until the Core answers).
//
// A shell call without a background shell has no record in the Core, so the
// dialog can instead show what the tool call carries (task 22.6 follow-up): the
// args are then command, output, status (running, exited, failed or killed),
// exit (the exit code, optional) and static=1; the dialog does not read the
// Core and does not poll.
const KindShellOutput store.DialogKind = "shell_output"

// ShellStaticArg is the argument that marks a Shell_Output_Dialog showing the
// output of the tool call itself.
const ShellStaticArg = "static"

// ShellOutputLimit is the most output the dialog keeps and shows, in bytes.
const ShellOutputLimit = 64 * 1024

// ShellPollInterval is the time between two reads of a running shell.
const ShellPollInterval = 1000 // milliseconds

// OmittedLine is shown above the output when earlier output was cut off.
const OmittedLine = "earlier output omitted"

// EffShellPoll asks the app to read a shell. Args: id, cursor (the byte offset
// to read from; empty for the first read, which takes the last ShellOutputLimit
// bytes), delay_ms (wait before reading). The result is ShellPolled.
const EffShellPoll store.EffectKind = "dlg21_shell_poll"

// ShellPolled is the result of EffShellPoll.
type ShellPolled struct {
	Msg
	ID       string
	Command  string
	Status   string // running, exited or killed
	ExitCode *int
	Output   string // new output since the cursor
	Cursor   int64  // offset of the next read
	Omitted  bool   // output before the first read was left out
	First    bool   // the answer to the first read
	Err      string
}

// ShellOutput shows the command, the status and the output of one shell. While
// the shell runs it polls every second and appends the new output; when the
// shell ends it shows the exit status and stops polling (Requirements 21.70 to
// 21.72).
type ShellOutput struct {
	emitter
	sty      style
	id       string
	command  string
	status   string
	exit     *int
	buf      []byte
	omitted  bool
	cursor   int64
	err      string
	copied   bool
	scroll   int // lines above the end; 0 follows the output
	lastRows int
	done     bool // no more polling
	polling  bool
	started  bool // the first read succeeded
	static   bool // shows the output of a tool call; nothing to read
}

// cursorArg is the cursor argument of the next read: empty until the first
// read succeeded.
func (d *ShellOutput) cursorArg() string {
	if !d.started {
		return ""
	}
	return strconv.FormatInt(d.cursor, 10)
}

// NewShellOutput creates the dialog and starts the first read.
func NewShellOutput(st store.State, id, command string) *ShellOutput {
	d := &ShellOutput{sty: styleOf(st), id: id, command: command, status: "running"}
	d.poll("", 0)
	return d
}

// NewShellOutputStatic creates the dialog for the output a tool call carries.
// It has no shell record to read, so it never polls. exit is the exit code, or
// empty when the call has none.
func NewShellOutputStatic(st store.State, command, output, status, exit string) *ShellOutput {
	d := &ShellOutput{sty: styleOf(st), command: command, status: status, done: true, static: true}
	if d.status == "" {
		d.status = "exited"
	}
	if n, err := strconv.Atoi(exit); err == nil {
		d.exit = &n
	}
	d.buf, d.omitted = TrimTail([]byte(strings.ToValidUTF8(output, "")), ShellOutputLimit)
	return d
}

func (d *ShellOutput) poll(cursor string, delayMS int) {
	if d.polling {
		return
	}
	d.polling = true
	d.effect(EffShellPoll, "id", d.id, "cursor", cursor, "delay_ms", strconv.Itoa(delayMS))
}

// TrimTail keeps the last limit bytes of b, starting at a whole character. It
// reports whether it cut something.
func TrimTail(b []byte, limit int) ([]byte, bool) {
	if len(b) <= limit {
		return b, false
	}
	b = b[len(b)-limit:]
	for len(b) > 0 && !utf8.RuneStart(b[0]) {
		b = b[1:]
	}
	return b, true
}

// Text returns the output the dialog holds.
func (d *ShellOutput) Text() string { return string(d.buf) }

// Status returns the status line: the status, and the exit code once the shell
// has exited.
func (d *ShellOutput) Status() string {
	s := d.status
	if d.exit != nil && d.status != "running" {
		s += " (exit " + strconv.Itoa(*d.exit) + ")"
	}
	return s
}

// Polling reports whether the dialog still reads the shell.
func (d *ShellOutput) Polling() bool { return !d.done }

// Update implements Updater.
func (d *ShellOutput) Update(msg any) Result {
	v, ok := msg.(ShellPolled)
	if !ok || v.ID != d.id {
		return Result{}
	}
	d.polling = false
	if v.Err != "" {
		// Keep the output and try again in a second while the dialog is open.
		d.err = v.Err
		d.poll(d.cursorArg(), ShellPollInterval)
		return Result{}
	}
	d.err = ""
	d.started = true
	if v.Command != "" {
		d.command = v.Command
	}
	if v.First {
		d.omitted = v.Omitted
	}
	d.status, d.exit = v.Status, v.ExitCode
	if v.Output != "" {
		var cut bool
		d.buf, cut = TrimTail(append(d.buf, v.Output...), ShellOutputLimit)
		d.omitted = d.omitted || cut
	}
	d.cursor = v.Cursor
	if v.Status == "running" || v.Status == "" {
		d.poll(d.cursorArg(), ShellPollInterval)
	} else {
		d.done = true
	}
	return Result{}
}

func (d *ShellOutput) lines(w int) []string {
	var out []string
	if d.omitted {
		out = append(out, d.sty.paint(tokWeak, OmittedLine))
	}
	text := strings.ReplaceAll(strings.TrimRight(string(d.buf), "\n"), "\r", "")
	if text != "" || !d.omitted {
		for _, l := range strings.Split(text, "\n") {
			out = append(out, strings.ReplaceAll(l, "\t", "    "))
		}
	}
	return out
}

// Key implements Dialog.
func (d *ShellOutput) Key(k Key) Result {
	d.copied = false
	switch {
	case k.Cancel(), k.Is("enter"), k.Text == "q":
		return Result{Done: true}
	case k.Text == "c":
		d.effect(EffCopyText, "text", d.command)
		d.copied = true
	case k.Text == "y":
		d.effect(EffCopyText, "text", string(d.buf))
		d.copied = true
	case k.Is("up"), k.Text == "k":
		d.scroll++
	case k.Is("down"), k.Text == "j":
		d.scroll--
	case k.Is("pgup"):
		d.scroll += max(d.lastRows-1, 1)
	case k.Is("pgdn"):
		d.scroll -= max(d.lastRows-1, 1)
	case k.Is("home"), k.Text == "g":
		d.scroll = 1 << 20
	case k.Is("end"), k.Text == "G":
		d.scroll = 0
	}
	if d.scroll < 0 {
		d.scroll = 0
	}
	return Result{}
}

// Mouse implements MouseHandler: the wheel scrolls.
func (d *ShellOutput) Mouse(m Mouse) Result {
	d.scroll -= m.Wheel * 3
	if d.scroll < 0 {
		d.scroll = 0
	}
	return Result{}
}

// Render implements Dialog.
func (d *ShellOutput) Render(w, h int) []string {
	head := "$ " + d.command
	status := d.Status()
	if d.status == "running" {
		status = d.sty.paint(tokWarning, status)
	} else if d.exit != nil && *d.exit != 0 || d.status == "killed" || d.status == "failed" {
		status = d.sty.paint(tokError, status)
	} else {
		status = d.sty.paint(tokSuccess, status)
	}
	body := []string{fit(head, w), fit(status, w)}
	if d.err != "" {
		body = append(body, fit(d.sty.errLine(d.err), w))
	}
	room := h - 2 - len(body)
	if room < 1 {
		room = 1
	}
	d.lastRows = room
	all := d.lines(w)
	maxScroll := max(len(all)-room, 0)
	if d.scroll > maxScroll {
		d.scroll = maxScroll
	}
	end := len(all) - d.scroll
	start := max(end-room, 0)
	for _, l := range all[start:end] {
		body = append(body, fit(l, w))
	}
	hint := "c copy command  y copy output  j/k scroll  esc close"
	if d.copied {
		hint = "Copied"
	}
	return frame("Shell output", body, hint, w, h)
}

func init() {
	Register(KindShellOutput, func(env Env, d store.DialogState) *Entry {
		if d.Args[ShellStaticArg] == "1" {
			a := d.Args
			return &Entry{Dialog: NewShellOutputStatic(env.State, a["command"], a["output"], a["status"], a["exit"])}
		}
		if d.Args["id"] == "" {
			return nil
		}
		return &Entry{Dialog: NewShellOutput(env.State, d.Args["id"], d.Args["command"])}
	})
}
