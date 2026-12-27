package dialogs

import (
	"sort"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
)

// categoryOrder is the order of the palette and help headings.
var categoryOrder = []string{"Session", "Model", "Agent", "Theme", "Prompt", "Timeline", "View", "App", "Dialog"}

// Category is the heading of an action: its id prefix, named for display.
func Category(a keys.Action) string {
	prefix := string(a)
	if i := strings.IndexByte(prefix, '.'); i >= 0 {
		prefix = prefix[:i]
	}
	switch prefix {
	case "session":
		return "Session"
	case "model":
		return "Model"
	case "agent":
		return "Agent"
	case "theme":
		return "Theme"
	case "composer":
		return "Prompt"
	case "timeline":
		return "Timeline"
	case "view":
		return "View"
	case "dialog":
		return "Dialog"
	}
	return "App"
}

func categoryRank(c string) int {
	for i, n := range categoryOrder {
		if n == c {
			return i
		}
	}
	return len(categoryOrder)
}

// Palette is the command palette: every registered action with its current
// key, a search field and, while the search is empty, headings by category
// (Requirement 12.1). Choosing an action closes the palette with the keys.Action
// as the result value; the app then runs it.
type Palette struct {
	list pickList
	res  keys.Resolved
}

// NewPalette creates the palette for the resolved key bindings.
func NewPalette(res keys.Resolved) *Palette {
	p := &Palette{res: res}
	p.list.Empty = "No matching command"
	p.list.refilter = p.rank
	p.rank("")
	return p
}

// rank rebuilds the rows for query: registry order grouped by category when the
// query is empty, fuzzy score order otherwise.
func (p *Palette) rank(query string) {
	items := keys.Palette(p.res, query).Items
	rows := make([]listRow, 0, len(items))
	for _, it := range items {
		key := it.Key
		r := listRow{ID: string(it.Action), Title: it.Title, Hint: key}
		if keys.Disabled(it.Action) {
			r.Disabled, r.Hint = true, "disabled" // Requirement 22.20
		}
		if strings.TrimSpace(query) == "" {
			r.Group = Category(it.Action)
		} else {
			r.Title = Category(it.Action) + ": " + it.Title
		}
		rows = append(rows, r)
	}
	if strings.TrimSpace(query) == "" {
		sort.SliceStable(rows, func(i, j int) bool { return categoryRank(rows[i].Group) < categoryRank(rows[j].Group) })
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
	return frame("Command palette", p.list.lines(w, h-2), "enter run  esc cancel", w, h)
}
