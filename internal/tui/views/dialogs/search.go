package dialogs

import (
	"strconv"
	"strings"
)

// SearchGroup names one of the four result groups of the search dialog.
type SearchGroup string

// The groups, in display order (Requirement 10.4).
const (
	GroupSessions     SearchGroup = "Sessions"
	GroupFiles        SearchGroup = "Files"
	GroupCommands     SearchGroup = "Commands"
	GroupDestinations SearchGroup = "Destinations"
)

// SearchGroups lists the groups in display order.
var SearchGroups = []SearchGroup{GroupSessions, GroupFiles, GroupCommands, GroupDestinations}

// MaxPerGroup is the most results shown for one group.
const MaxPerGroup = 50

// SearchEntry is one searchable item.
type SearchEntry struct {
	ID     string
	Title  string
	Detail string // secondary text, searched too
}

// SearchChoice is the Value of an accepted search.
type SearchChoice struct {
	Group SearchGroup
	ID    string
}

// SearchSource holds what the search dialog searches. Sessions, Commands and
// Destinations are matched in memory on every keystroke. Files asks the Core;
// it must answer within the dialog's update budget or fail.
type SearchSource struct {
	Sessions     []SearchEntry
	Commands     []SearchEntry
	Destinations []SearchEntry
	// LoadCommands, when set, loads the commands when the dialog opens and
	// again on retry; Commands is then ignored.
	LoadCommands func() ([]SearchEntry, error)
	Files        func(query string) ([]SearchEntry, error)
}

// MatchEntries returns the entries whose title or detail contains query,
// ignoring case, in their original order and at most limit of them.
func MatchEntries(list []SearchEntry, query string, limit int) []SearchEntry {
	q := strings.ToLower(strings.TrimSpace(query))
	var out []SearchEntry
	for _, e := range list {
		if len(out) >= limit {
			break
		}
		if q == "" || strings.Contains(strings.ToLower(e.Title), q) || strings.Contains(strings.ToLower(e.Detail), q) {
			out = append(out, e)
		}
	}
	return out
}

type searchRow struct {
	header bool
	text   string
	group  SearchGroup
	id     string
}

// Search is the global search dialog. One field searches sessions, files,
// commands and destinations; results are grouped by those four types, at most
// MaxPerGroup per group, and recomputed on every keystroke.
type Search struct {
	Title string
	src   SearchSource

	query    []rune
	groups   map[SearchGroup][]SearchEntry
	errs     map[SearchGroup]string
	commands []SearchEntry
	cmdErr   string
	rows     []searchRow
	selIdx   []int // indices into rows that can be chosen
	cursor   int   // index into selIdx
	top      int
}

// NewSearch creates the dialog with the empty query: the first entries of
// each local group.
func NewSearch(src SearchSource) *Search {
	s := &Search{Title: "Search", src: src, commands: src.Commands}
	s.loadCommands()
	s.recompute()
	return s
}

// Query returns the typed text.
func (s *Search) Query() string { return string(s.query) }

// Results returns the entries of a group as currently listed.
func (s *Search) Results(g SearchGroup) []SearchEntry { return s.groups[g] }

// GroupError returns the failure text of a group, "" when it is fine.
func (s *Search) GroupError(g SearchGroup) string { return s.errs[g] }

func (s *Search) loadCommands() {
	if s.src.LoadCommands == nil {
		return
	}
	list, err := s.src.LoadCommands()
	if err != nil {
		s.commands = nil
		s.cmdErr = ErrText("Loading commands failed", err)
		return
	}
	s.commands, s.cmdErr = list, ""
}

// Empty reports whether no group has a result and no group failed.
func (s *Search) Empty() bool {
	if len(s.errs) > 0 {
		return false
	}
	for _, g := range SearchGroups {
		if len(s.groups[g]) > 0 {
			return false
		}
	}
	return true
}

func (s *Search) recompute() {
	q := s.Query()
	s.groups = map[SearchGroup][]SearchEntry{
		GroupSessions:     MatchEntries(s.src.Sessions, q, MaxPerGroup),
		GroupCommands:     MatchEntries(s.commands, q, MaxPerGroup),
		GroupDestinations: MatchEntries(s.src.Destinations, q, MaxPerGroup),
	}
	s.errs = map[SearchGroup]string{}
	if s.cmdErr != "" {
		s.errs[GroupCommands] = s.cmdErr
	}
	if s.src.Files != nil && strings.TrimSpace(q) != "" {
		files, err := s.src.Files(q)
		if err != nil {
			s.errs[GroupFiles] = ErrText("Files search failed", err)
		} else if len(files) > MaxPerGroup {
			files = files[:MaxPerGroup]
		}
		s.groups[GroupFiles] = files
	}
	s.rebuild()
}

func (s *Search) rebuild() {
	s.rows, s.selIdx = s.rows[:0], s.selIdx[:0]
	for _, g := range SearchGroups {
		list := s.groups[g]
		errText := s.errs[g]
		if len(list) == 0 && errText == "" {
			continue
		}
		s.rows = append(s.rows, searchRow{header: true, text: string(g) + " (" + strconv.Itoa(len(list)) + ")"})
		if errText != "" {
			s.rows = append(s.rows, searchRow{text: "  ! " + errText + " (ctrl+r retry)"})
		}
		for _, e := range list {
			text := "  " + e.Title
			if e.Detail != "" {
				text += "  " + e.Detail
			}
			s.selIdx = append(s.selIdx, len(s.rows))
			s.rows = append(s.rows, searchRow{text: text, group: g, id: e.ID})
		}
	}
	if s.cursor >= len(s.selIdx) {
		s.cursor = len(s.selIdx) - 1
	}
	if s.cursor < 0 {
		s.cursor = 0
	}
	s.top = 0
}

// Key implements Dialog.
func (s *Search) Key(k Key) Result {
	switch {
	case k.Cancel():
		return Result{Done: true}
	case k.Is("enter"):
		if s.cursor < len(s.selIdx) {
			r := s.rows[s.selIdx[s.cursor]]
			return Result{Done: true, Accepted: true, Value: SearchChoice{Group: r.group, ID: r.id}}
		}
	case k.Is("up"), k.Is("ctrl+p"):
		s.move(-1)
	case k.Is("down"), k.Is("ctrl+n"):
		s.move(1)
	case k.Is("ctrl+r"):
		if len(s.errs) > 0 {
			if s.cmdErr != "" {
				s.loadCommands()
			}
			s.recompute()
		}
	case k.Is("backspace"):
		if n := len(s.query); n > 0 {
			s.query = s.query[:n-1]
			s.cursor = 0
			s.recompute()
		}
	case k.Is("ctrl+u"):
		s.query = nil
		s.cursor = 0
		s.recompute()
	case k.Text != "" && !k.Chord.Ctrl && !k.Chord.Alt:
		s.query = append(s.query, []rune(strings.ReplaceAll(k.Text, "\n", " "))...)
		s.cursor = 0
		s.recompute()
	}
	return Result{}
}

func (s *Search) move(d int) {
	if n := len(s.selIdx); n > 0 {
		s.cursor = ((s.cursor+d)%n + n) % n
	}
}

// Mouse implements MouseHandler: the wheel moves the cursor and a click
// chooses the row under the pointer. Row 0 is the title, row 1 the field.
func (s *Search) Mouse(m Mouse) Result {
	if m.Wheel != 0 {
		s.move(m.Wheel)
		return Result{}
	}
	row := s.top + m.Y - 2
	for i, ix := range s.selIdx {
		if ix == row {
			s.cursor = i
			return s.Key(Key{Chord: enterChord()})
		}
	}
	return Result{}
}

// Render implements Dialog.
func (s *Search) Render(w, h int) []string {
	room := h - 3
	if room < 1 {
		room = 1
	}
	body := []string{fit("> "+s.Query(), w)}
	if s.Empty() {
		msg := "No results"
		if q := strings.TrimSpace(s.Query()); q != "" {
			msg += " for \"" + q + "\""
		}
		body = append(body, fit("  "+msg, w))
		return frame(s.Title, body, "esc close", w, h)
	}
	cur := -1
	if s.cursor < len(s.selIdx) {
		cur = s.selIdx[s.cursor]
	}
	if cur >= 0 {
		if cur < s.top {
			s.top = cur
		}
		if cur >= s.top+room {
			s.top = cur - room + 1
		}
	}
	for i := s.top; i < len(s.rows) && i < s.top+room; i++ {
		r := s.rows[i]
		if i == cur {
			body = append(body, selected(r.text, w))
		} else {
			body = append(body, fit(r.text, w))
		}
	}
	return frame(s.Title, body, "enter open  esc close", w, h)
}
