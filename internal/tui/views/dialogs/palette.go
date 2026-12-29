package dialogs

import (
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
)

// Palette is the Command_Palette: the commands of the reference groups with
// their chords, a search field and, while the search is empty, a heading per
// group with the Suggested group first. While searching the rows are ranked by
// score, show the plain title and carry the group in the right column.
// Choosing a row closes the palette with the keys.Action as the result value;
// the app then runs it. A settings row has a keys.SettingAction value.
type Palette struct {
	list pickList
	res  keys.Resolved
}

// NewPalette creates the palette for the resolved key bindings.
func NewPalette(res keys.Resolved) *Palette {
	p := &Palette{res: res}
	p.list.Empty = "No matching command"
	p.list.Placeholder = "Search commands"
	p.list.refilter = p.rank
	p.rank("")
	return p
}

// rank rebuilds the rows for query.
func (p *Palette) rank(query string) {
	items := keys.Palette(p.res, query).Items
	searching := strings.TrimSpace(query) != ""
	rows := make([]listRow, 0, len(items))
	for _, it := range items {
		r := listRow{ID: string(it.Action), Title: it.Title, Hint: it.Hint()}
		if searching {
			if r.Hint == "" {
				r.Hint = it.Group
			} else {
				r.Hint = it.Group + " · " + r.Hint
			}
		} else {
			r.Group = it.Group
		}
		rows = append(rows, r)
	}
	p.list.setRows(rows)
}

// Filter returns the search text.
func (p *Palette) Filter() string { return p.list.filter }

// Rows returns the visible rows as "title<TAB>key" strings, for tests and
// golden output.
func (p *Palette) Rows() []string {
	var out []string
	for _, r := range p.list.visibleRows() {
		out = append(out, r.Title+"\t"+r.Hint)
	}
	return out
}

// Key implements Dialog.
func (p *Palette) Key(k Key) Result {
	switch {
	case k.Cancel():
		return Result{Done: true}
	case k.Is("enter"):
		if r, ok := p.list.cur(); ok && !r.Disabled {
			return Result{Done: true, Accepted: true, Value: keys.Action(r.ID)}
		}
		return Result{}
	}
	p.list.key(k)
	return Result{}
}

// Mouse implements MouseHandler.
func (p *Palette) Mouse(m Mouse) Result {
	if r, ok := p.list.mouse(m); ok && !r.Disabled {
		return Result{Done: true, Accepted: true, Value: keys.Action(r.ID)}
	}
	return Result{}
}

// Render implements Dialog.
func (p *Palette) Render(w, h int) []string {
	body := p.list.lines(w, h-1)
	if len(body) > h-1 {
		body = body[:h-1]
	}
	return append([]string{titleLine("Commands", "esc", w)}, body...)
}
