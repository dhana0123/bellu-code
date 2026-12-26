package screens

import (
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// ThemeLockPick is the Value of the result of the lock dialog: the chosen
// preference and the string saved to `tui.theme_mode`.
type ThemeLockPick struct {
	Pref   theme.ModePref
	Stored string
}

// ThemeLock is the `Lock theme mode` dialog (Requirement 21.107): Auto, Light
// and Dark, with the current value marked.
type ThemeLock struct {
	rows    []theme.ModeChoice
	cur     int
	current theme.ModePref
	p       Painter
}

// NewThemeLock creates the dialog for the stored `tui.theme_mode` value. The
// cursor starts on the current row.
func NewThemeLock(stored string, p Painter) *ThemeLock {
	cur, _ := theme.ParseModePref(stored)
	d := &ThemeLock{rows: theme.ModeChoices(), current: cur, p: p}
	for i, r := range d.rows {
		if r.Pref == cur {
			d.cursor(i)
		}
	}
	return d
}

func (d *ThemeLock) cursor(i int) { d.cur = min(max(i, 0), len(d.rows)-1) }

// Cursor returns the row under the cursor.
func (d *ThemeLock) Cursor() int { return d.cur }

// Key implements dialogs.Dialog.
func (d *ThemeLock) Key(k dialogs.Key) dialogs.Result {
	switch {
	case k.Cancel():
		return dialogs.Result{Done: true}
	case k.Is("up"), k.Is("ctrl+p"), k.Is("k"):
		d.cursor(d.cur - 1)
	case k.Is("down"), k.Is("ctrl+n"), k.Is("j"):
		d.cursor(d.cur + 1)
	case k.Is("enter"):
		r := d.rows[d.cur]
		return dialogs.Result{Done: true, Accepted: true, Value: ThemeLockPick{Pref: r.Pref, Stored: r.Stored}}
	}
	return dialogs.Result{}
}

// Mouse implements dialogs.MouseHandler: a click on a row chooses it. Row 0 is
// the title.
func (d *ThemeLock) Mouse(m dialogs.Mouse) dialogs.Result {
	if m.Wheel != 0 {
		d.cursor(d.cur + m.Wheel)
		return dialogs.Result{}
	}
	if i := m.Y - 1; i >= 0 && i < len(d.rows) {
		d.cursor(i)
		return d.Key(dialogs.Key{Chord: keys.Chord{Key: "enter"}})
	}
	return dialogs.Result{}
}

// Render implements dialogs.Dialog.
func (d *ThemeLock) Render(w, h int) []string {
	rows := []string{fit(d.p.Paint("primary", "Lock theme mode"), w)}
	for i, r := range d.rows {
		mark := "  "
		if r.Pref == d.current {
			mark = "● "
		}
		line := fit(mark+r.Title, w)
		if i == d.cur {
			line = "\x1b[7m" + line + "\x1b[0m"
		}
		rows = append(rows, line)
	}
	for len(rows) < h-1 {
		rows = append(rows, "")
	}
	rows = append(rows, fit(d.p.Paint("text-weak", "enter choose   esc cancel"), w))
	if len(rows) > h {
		rows = rows[:h]
	}
	return rows
}

var (
	_ dialogs.Dialog       = (*ThemeLock)(nil)
	_ dialogs.MouseHandler = (*ThemeLock)(nil)
)
