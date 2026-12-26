package dialogs

import (
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

// KindStash is the dialog kind of the stash list.
const KindStash store.DialogKind = "stash"

// StashSource is the part of *statefiles.Store the stash list uses.
type StashSource interface {
	StashList() []statefiles.StashEntry
	StashTake(i int) (statefiles.StashEntry, bool)
	StashDelete(i int) bool
}

var _ StashSource = (*statefiles.Store)(nil)

// StashRestore is the result value of the stash list: the entry that was taken
// out of the stash. The app puts its text into the composer.
type StashRestore struct{ Entry statefiles.StashEntry }

// StashDialog lists the stashed drafts, newest first. Enter restores the entry
// (removing it from the stash), ctrl+d deletes it.
type StashDialog struct {
	list pickList
	src  StashSource
}

// NewStashDialog creates the list over src.
func NewStashDialog(src StashSource) *StashDialog {
	d := &StashDialog{src: src}
	d.list.Empty = "Stash is empty"
	d.reload()
	return d
}

func (d *StashDialog) reload() {
	var rows []listRow
	for i, e := range d.src.StashList() {
		line := strings.TrimSpace(e.FirstLine())
		if line == "" {
			line = "(attachments only)"
		}
		hint := ""
		if n := len(e.Attachments); n > 0 {
			hint = strconv.Itoa(n) + " att."
		}
		rows = append(rows, listRow{ID: strconv.Itoa(i), Title: line, Hint: hint, Fields: []string{e.Text}})
	}
	d.list.setRows(rows)
}

// Count returns the number of visible rows.
func (d *StashDialog) Count() int { return len(d.list.visibleRows()) }

func (d *StashDialog) index() (int, bool) {
	r, ok := d.list.cur()
	if !ok {
		return 0, false
	}
	i, err := strconv.Atoi(r.ID)
	return i, err == nil
}

// Key implements Dialog.
func (d *StashDialog) Key(k Key) Result {
	switch {
	case k.Cancel():
		return Result{Done: true}
	case k.Is("enter"):
		if i, ok := d.index(); ok {
			if e, ok := d.src.StashTake(i); ok {
				return Result{Done: true, Accepted: true, Value: StashRestore{Entry: e}}
			}
			d.reload()
		}
	case k.Is("ctrl+d"), k.Is("delete"):
		if i, ok := d.index(); ok {
			d.src.StashDelete(i)
			d.reload()
		}
	default:
		d.list.key(k)
	}
	return Result{}
}

// Render implements Dialog.
func (d *StashDialog) Render(w, h int) []string {
	return frame("Stash", d.list.lines(w, h-2), "enter restore  ctrl+d delete  esc cancel", w, h)
}
