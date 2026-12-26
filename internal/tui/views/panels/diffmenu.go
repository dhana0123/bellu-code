package panels

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/render"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// The Diff_Viewer file menu (Requirements 22.54 and 22.55): a one-column menu
// opened at the pointer by the right mouse button on a file, or at the selected
// file by the menu key. It closes on esc, on a click outside and on a second
// right click.

// Effect kinds of the file menu. The app registers their handlers.
const (
	// EffDiffCopyPath copies a path to the clipboard. Args: path.
	EffDiffCopyPath store.EffectKind = "panel.diff.copy_path"
	// EffDiffOpenFile opens a file with the platform opener. Args: path, the
	// absolute path of the file.
	EffDiffOpenFile store.EffectKind = "panel.diff.open_file"
)

// DiffMenuPointer is the message the root sends for a right click inside the
// Diff_Viewer body. X and Y are relative to the body area.
type DiffMenuPointer struct{ X, Y int }

// MenuItem is one entry of the file menu.
type MenuItem struct {
	ID    string
	Label string
}

// Item ids.
const (
	MenuMark = "mark"
	MenuCopy = "copy"
	MenuOpen = "open"
)

// MenuItems returns the entries of the menu for a file: `Mark reviewed` or
// `Mark not reviewed`, `Copy path`, and `Open file` only when the file exists on
// this machine (local). An empty file name gives no entries.
func MenuItems(file string, marked, local bool) []MenuItem {
	if file == "" {
		return nil
	}
	mark := "Mark reviewed"
	if marked {
		mark = "Mark not reviewed"
	}
	out := []MenuItem{{MenuMark, mark}, {MenuCopy, "Copy path"}}
	if local {
		out = append(out, MenuItem{MenuOpen, "Open file"})
	}
	return out
}

// ClampMenu returns the top-left cell of a menu mw cells wide and mh rows high
// opened at (x, y) on a screen of w by h cells: the menu moves left and up as
// far as needed to lie inside the screen.
func ClampMenu(x, y, w, h, mw, mh int) (int, int) {
	x = min(x, w-mw)
	y = min(y, h-mh)
	return max(x, 0), max(y, 0)
}

type diffMenu struct {
	file   int // index in DiffViewer.files
	items  []MenuItem
	cursor int
	x, y   int // top-left cell in the body area
	w      int
}

// MenuOpen reports whether the file menu is open.
func (v *DiffViewer) MenuOpen() bool { return v.menu != nil }

// MenuLabels returns the labels of the open menu, nil when closed.
func (v *DiffViewer) MenuLabels() []string {
	if v.menu == nil {
		return nil
	}
	out := make([]string, len(v.menu.items))
	for i, it := range v.menu.items {
		out[i] = it.Label
	}
	return out
}

// diffLocal reports whether the changed file exists under the directory of the
// session on this machine (Requirement 22.55).
func (v *DiffViewer) diffLocal(env dialogs.Env, path string) bool {
	abs := v.absPath(env, path)
	if abs == "" {
		return false
	}
	return statFile(abs)
}

func (v *DiffViewer) absPath(env dialogs.Env, path string) string {
	ss := env.State.Sessions[v.session]
	if ss == nil || ss.Meta.Directory == "" || path == "" {
		return ""
	}
	return joinUnder(ss.Meta.Directory, path)
}

// openMenu opens the menu for file i at body cell (x, y).
func (v *DiffViewer) openMenu(env dialogs.Env, i, x, y int) {
	if i < 0 || i >= len(v.files) || v.lastW <= 0 {
		v.menu = nil
		return
	}
	f := v.files[i]
	items := MenuItems(f.Path, v.isMarked(f), v.diffLocal(env, f.Path))
	if len(items) == 0 {
		v.menu = nil
		return
	}
	mw := 0
	for _, it := range items {
		mw = max(mw, render.Width(it.Label))
	}
	mw += 4 // borders and one space of padding at each side
	h := max(v.vh+2*v.bodyY, len(items)+2)
	mx, my := ClampMenu(x, y, v.lastW, h, mw, len(items)+2)
	v.menu = &diffMenu{file: i, items: items, x: mx, y: my, w: mw}
}

// menuKey handles a key while the menu is open and always consumes it.
func (v *DiffViewer) menuKey(env dialogs.Env, k dialogs.Key) DiffOutcome {
	m := v.menu
	switch {
	case k.Is("esc"):
		v.menu = nil
	case k.Is("up"), k.Is("k"):
		m.cursor = (m.cursor + len(m.items) - 1) % len(m.items)
	case k.Is("down"), k.Is("j"), k.Is("tab"):
		m.cursor = (m.cursor + 1) % len(m.items)
	case k.Is("enter"), k.Is("space"):
		return v.menuPick(env, m.cursor)
	case k.Is("."):
		v.menu = nil // the menu key toggles
	}
	return DiffOutcome{}
}

// menuPick runs entry i and closes the menu.
func (v *DiffViewer) menuPick(env dialogs.Env, i int) DiffOutcome {
	m := v.menu
	v.menu = nil
	if m == nil || i < 0 || i >= len(m.items) || m.file >= len(v.files) {
		return DiffOutcome{}
	}
	f := v.files[m.file]
	switch m.items[i].ID {
	case MenuMark:
		v.marks.Toggle(v.reviewKey(f), diffText(f))
		v.rev++
	case MenuCopy:
		return DiffOutcome{Effects: []store.Effect{store.NewEffect(EffDiffCopyPath, "path", f.Path)}}
	case MenuOpen:
		if abs := v.absPath(env, f.Path); abs != "" {
			return DiffOutcome{Effects: []store.Effect{store.NewEffect(EffDiffOpenFile, "path", abs)}}
		}
	}
	return DiffOutcome{}
}

// menuMouse handles a left click while the menu is open: on an entry it runs
// it, anywhere else it closes the menu. Body cells.
func (v *DiffViewer) menuMouse(env dialogs.Env, x, y int) DiffOutcome {
	m := v.menu
	row := y - m.y - 1
	if x > m.x && x < m.x+m.w-1 && row >= 0 && row < len(m.items) {
		return v.menuPick(env, row)
	}
	v.menu = nil
	return DiffOutcome{}
}

// rightClick opens, moves or closes the menu for a right click at body cell
// (x, y): on a file of the tree or on a file heading it opens at the pointer; a
// second right click closes it.
func (v *DiffViewer) rightClick(env dialogs.Env, x, y int) {
	if v.menu != nil {
		v.menu = nil
		return
	}
	if v.tw > 0 && x < v.tw && y >= v.bodyY {
		if i := y - v.bodyY + v.treeTop; i >= 0 && i < len(v.tree) && v.tree[i].File >= 0 {
			v.selectFile(v.tree[i].File)
			v.openMenu(env, v.tree[i].File, x, y)
		}
		return
	}
	if f, ok := v.headingAt(y - v.bodyY); ok {
		v.selectFile(f)
		v.openMenu(env, f, x, y)
	}
}

// keyMenu opens the menu for the selected file at the top of the diff area.
func (v *DiffViewer) keyMenu(env dialogs.Env) {
	if v.menu != nil {
		v.menu = nil
		return
	}
	if v.sel < 0 || v.sel >= len(v.files) {
		return
	}
	x := 0
	if v.tw > 0 {
		x = v.tw + 1
	}
	v.openMenu(env, v.sel, x, v.bodyY)
}

// overlayMenu draws the open menu on the rows of the screen (rows[0] is the
// first row the viewer returns).
func (v *DiffViewer) overlayMenu(rows []string, w int) {
	m := v.menu
	if m == nil || m.w > w {
		return
	}
	box := make([]string, 0, len(m.items)+2)
	box = append(box, v.paint("primary", false, "┌"+strings.Repeat("─", m.w-2)+"┐"))
	for i, it := range m.items {
		label := " " + it.Label + strings.Repeat(" ", max(m.w-4-render.Width(it.Label), 0)) + " "
		if i == m.cursor {
			label = v.paint("primary", true, label)
		} else {
			label = v.paint("text-strong", false, label)
		}
		box = append(box, v.paint("primary", false, "│")+label+v.paint("primary", false, "│"))
	}
	box = append(box, v.paint("primary", false, "└"+strings.Repeat("─", m.w-2)+"┘"))
	for i, b := range box {
		r := m.y + i
		if r < 0 || r >= len(rows) {
			continue
		}
		rows[r] = spliceCells(rows[r], m.x, m.w, b)
	}
}

// headingAt returns the file whose heading is on viewport row vrow of the diff
// area.
func (v *DiffViewer) headingAt(vrow int) (int, bool) {
	if vrow < 0 || vrow >= v.vh {
		return 0, false
	}
	row := v.top + vrow
	for i, s := range v.content().starts {
		if s == row {
			return i, true
		}
	}
	return 0, false
}

func statFile(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir()
}

// joinUnder returns dir joined with the relative path, or "" when the result
// would leave dir.
func joinUnder(dir, path string) string {
	if filepath.IsAbs(path) {
		return ""
	}
	abs := filepath.Join(dir, filepath.FromSlash(path))
	rel, err := filepath.Rel(dir, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ""
	}
	return abs
}

// spliceCells replaces the w cells of line that start at cell x with box,
// keeping the rest of the line and its styles. A line shorter than x is padded.
func spliceCells(line string, x, w int, box string) string {
	var left, right strings.Builder
	var active string // styles in force at the current cell
	started := false
	col := 0
	rs := []rune(line)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		if r == 0x1b {
			j := i + 1
			if j < len(rs) && rs[j] == '[' {
				j++
				for j < len(rs) && (rs[j] < '@' || rs[j] > '~') {
					j++
				}
			}
			seq := string(rs[i:min(j+1, len(rs))])
			i = j
			if seq == render.Reset || seq == "\x1b[m" {
				active = ""
			} else {
				active += seq
			}
			switch {
			case col < x:
				left.WriteString(seq)
			case col >= x+w && started:
				right.WriteString(seq)
			}
			continue
		}
		cw := render.Width(string(r))
		switch {
		case col+cw <= x:
			left.WriteRune(r)
		case col >= x+w:
			if !started {
				started = true
				// the styles in force at the cut carry on into the rest of the line
				right.WriteString(active)
			}
			right.WriteRune(r)
		}
		col += cw
	}
	l := left.String()
	if col < x {
		l += strings.Repeat(" ", x-col)
	}
	return l + render.Reset + box + render.Reset + right.String()
}
