package app

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/views/screens"
)

// CrashLogDir is the folder of the log file written when the user quits from
// the Error_Screen. Empty uses the temporary directory.
var CrashLogDir string

// recovered turns a panic in the update or view code into the Error_Screen
// (Requirement 21.111). It runs in a deferred call, so debug.Stack still shows
// the frames of the panic.
func (m *Model) recovered(v any) {
	sc := m.scr
	if sc == nil {
		panic(v)
	}
	stack := string(debug.Stack())
	osName, termName := crashEnv(m.getenv)
	sc.crash = &screens.Crash{
		Message: dialogs.Redact(fmt.Sprint(v)),
		Stack:   dialogs.Redact(stack),
		Version: installedVersion(),
		OS:      osName,
		Term:    termName,
		Dark:    m.st.Theme.Mode != "light",
		NoColor: os.Getenv("NO_COLOR") != "",
	}
	m.frame, _ = m.screenFrame()
}

// safeRender draws the frame, or the Error_Screen when drawing panics.
func (m *Model) safeRender() (frame string) {
	if m.scr != nil && m.scr.crash == nil {
		defer func() {
			if r := recover(); r != nil {
				m.recovered(r)
				frame = m.frame
			}
		}()
	}
	return m.render()
}

// Crashed reports whether the Error_Screen is showing.
func (m *Model) Crashed() bool { return m.scr != nil && m.scr.crash != nil }

// CrashReport returns the report of the crash, empty when none happened.
func (m *Model) CrashReport() string {
	if !m.Crashed() {
		return ""
	}
	return m.scr.crash.Report()
}

// CrashExit writes the crash report to a log file and returns its path. The
// `bellu` command calls it after the program ended and the terminal was
// restored, to print the path as in Requirement 14.4 (Requirement 21.113). It
// returns "" when nothing crashed or the file cannot be written; the report is
// then the text to print instead.
func (m *Model) CrashExit() (logPath, report string) {
	if !m.Crashed() {
		return "", ""
	}
	report = m.scr.crash.Report()
	dir := CrashLogDir
	if dir == "" {
		dir = os.TempDir()
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", report
	}
	p := filepath.Join(dir, "tui-crash-"+m.now().UTC().Format("20060102T150405.000000000Z")+".log")
	if err := os.WriteFile(p, []byte(report), 0o600); err != nil {
		return "", report
	}
	return p, report
}

// crashApply is apply while the Error_Screen shows: it takes the keys c, r and
// q, scrolls the stack trace and keeps the stream wait alive.
func (m *Model) crashApply(msg any) []command {
	sc := m.scr
	var cmds []command
	switch v := msg.(type) {
	case eventIn:
		cmds = append(cmds, command{wait: true}) // drop the event, keep reading
	case tea.WindowSizeMsg:
		m.st.Size = store.Size{Width: v.Width, Height: v.Height}
	case tea.MouseWheelMsg:
		n := 3
		if tea.Mouse(v).Button == tea.MouseWheelUp {
			n = -3
		}
		sc.crash.Scroll(n, screens.CrashStackRows(m.st.Size.Height))
	case tea.KeyPressMsg:
		key := tea.Key(v).Keystroke()
		switch sc.crash.Key(key, screens.CrashStackRows(m.st.Size.Height)) {
		case screens.CrashCopy:
			cmds = append(cmds, m.effects(store.NewEffect(screens.EffCopy, "text", sc.crash.Report(), "label", "Copied"))...)
		case screens.CrashRestart:
			cmds = append(cmds, m.restart()...)
		case screens.CrashQuit:
			cmds = append(cmds, command{quit: true})
		}
	case effectDone:
		for _, r := range v.msgs {
			if c, ok := r.(copyDone); ok {
				sc.crash.Notice = "Copied"
				if c.Err != "" {
					sc.crash.Notice = "Copy failed"
				}
			}
		}
	}
	if sc.crash != nil {
		m.frame, _ = m.screenFrame()
	}
	return cmds
}

// restart rebuilds the model from the Core and shows the Home_View
// (Requirement 21.112). It builds the model with the options the program
// started with, without the launch route, and keeps the terminal size.
func (m *Model) restart() []command {
	sc := m.scr
	opts := sc.opts
	opts.Start, opts.Prompt = nil, ""
	size := m.st.Size
	fresh := New(opts)
	fresh.scr.reg = sc.reg
	fresh.scr.coreVersion = sc.coreVersion
	*m = *fresh
	m.st.Size = size
	m.scr.splash.OnData(m.now()) // no splash: the Core was reachable before
	m.frame = ""
	// The stream wait that ran before the crash is still pending and carries
	// on, so the restart adds no second reader.
	var cmds []command
	for _, c := range m.start() {
		if c.wait {
			continue
		}
		cmds = append(cmds, c)
	}
	return cmds
}

// installedVersion is the version of this executable: the one the `bellu`
// command set, or the module version of the build.
func installedVersion() string {
	if InstalledVersion != "" {
		return InstalledVersion
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" {
		return bi.Main.Version
	}
	return ""
}
