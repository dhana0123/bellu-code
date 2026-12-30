package dialogs

import (
	"io/fs"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/term"
)

// KindPathMenu is the dialog kind of the Path_Menu (Requirements 22.61, 22.62).
// Argument: path, the absolute path the menu acts on.
const KindPathMenu store.DialogKind = "path_menu"

// Path_Menu item ids.
const (
	PathCopy   = "copy"
	PathReveal = "reveal"
)

// Effects of the Path_Menu. The app registers a handler for each through
// app.RegisterEffect; both show their own toast.
const (
	EffCopyPath store.EffectKind = "dlg_copy_path" // path: copies it, toast `Path copied to clipboard`
	EffOpenPath store.EffectKind = "dlg_open_path" // path: opens the folder, error toast on failure
)

// PathEnv is what PathMenuItems asks of the machine. Zero fields use the real
// system, so tests inject fakes.
type PathEnv struct {
	Getenv   func(string) string
	GOOS     string
	LookPath func(string) (string, error)
	Stat     func(string) (fs.FileInfo, error)
}

func (e PathEnv) withDefaults() PathEnv {
	if e.Getenv == nil {
		e.Getenv = os.Getenv
	}
	if e.GOOS == "" {
		e.GOOS = runtime.GOOS
	}
	if e.LookPath == nil {
		e.LookPath = exec.LookPath
	}
	if e.Stat == nil {
		e.Stat = os.Stat
	}
	return e
}

// IsLocal reports whether the TUI runs on a local terminal: neither
// SSH_CONNECTION nor SSH_TTY is set.
func (e PathEnv) IsLocal() bool {
	e = e.withDefaults()
	return e.Getenv("SSH_CONNECTION") == "" && e.Getenv("SSH_TTY") == ""
}

// CanReveal reports whether `Reveal folder` can run for path: the terminal is
// local, path is an existing folder and the platform opener is found.
func (e PathEnv) CanReveal(path string) bool {
	e = e.withDefaults()
	if strings.TrimSpace(path) == "" || !e.IsLocal() {
		return false
	}
	fi, err := e.Stat(path)
	if err != nil || !fi.IsDir() {
		return false
	}
	return term.OpenerFound(term.OpenEnv{GOOS: e.GOOS, LookPath: e.LookPath})
}

// PathMenuItems lists the actions of the Path_Menu for path: `Copy path`
// always, and `Reveal folder` exactly when env.CanReveal(path).
func PathMenuItems(path string, env PathEnv) []Item {
	items := []Item{{ID: PathCopy, Title: "Copy path"}}
	if env.CanReveal(path) {
		items = append(items, Item{ID: PathReveal, Title: "Reveal folder"})
	}
	return items
}

// PathMenu is the Dialog that lists PathMenuItems. Choosing an item closes it
// and emits the effect of the item.
type PathMenu struct {
	emitter
	path string
	sel  *Select
}

// NewPathMenu creates the menu for path.
func NewPathMenu(path string, env PathEnv) *PathMenu {
	return &PathMenu{path: path, sel: NewSelect("Path", PathMenuItems(path, env))}
}

// Path returns the path the menu acts on.
func (m *PathMenu) Path() string { return m.path }

// Items returns the listed items.
func (m *PathMenu) Items() []Item { return m.sel.Items }

func (m *PathMenu) wrap(r Result) Result {
	if !r.Done || !r.Accepted {
		return r
	}
	switch r.Value {
	case PathCopy:
		m.effect(EffCopyPath, "path", m.path)
	case PathReveal:
		m.effect(EffOpenPath, "path", m.path)
	}
	return Result{Done: true, Accepted: true, Value: r.Value}
}

// Key implements Dialog.
func (m *PathMenu) Key(k Key) Result { return m.wrap(m.sel.Key(k)) }

// Mouse implements MouseHandler.
func (m *PathMenu) Mouse(ev Mouse) Result { return m.wrap(m.sel.Mouse(ev)) }

// Render implements Dialog.
func (m *PathMenu) Render(w, h int) []string { return m.sel.Render(w, h) }

// PathMenuState returns the DialogState that opens the Path_Menu for path.
func PathMenuState(path string) store.DialogState {
	return store.DialogState{Kind: KindPathMenu, Args: map[string]string{"path": path}}
}

func init() {
	Register(KindPathMenu, func(_ Env, d store.DialogState) *Entry {
		p := d.Args["path"]
		if p == "" {
			return nil
		}
		return &Entry{Dialog: NewPathMenu(p, PathEnv{})}
	})
}
