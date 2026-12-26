package composer

import (
	"context"
	"strings"
	"sync"
	"time"
)

// PopupLimit is the most rows a popup shows.
const PopupLimit = 50

// MentionDebounce is the quiet time before a file search starts.
const MentionDebounce = 50 * time.Millisecond

// EmptyRowText is the label of the single row shown when nothing matches.
const EmptyRowText = "No matches"

// Item is one popup entry.
type Item struct {
	Name   string
	Detail string
	Kind   string // "command", "skill", "file" or "agent"
}

// Filter returns the items whose name contains query (case-insensitive), prefix
// matches first, capped at limit. The input order is kept within each group.
func Filter(items []Item, query string, limit int) []Item {
	q := strings.ToLower(query)
	var pre, rest []Item
	for _, it := range items {
		n := strings.ToLower(it.Name)
		switch {
		case q == "" || strings.HasPrefix(n, q):
			pre = append(pre, it)
		case strings.Contains(n, q):
			rest = append(rest, it)
		}
	}
	out := append(pre, rest...)
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// PopupKind selects the trigger of a popup.
type PopupKind int

const (
	SlashPopup PopupKind = iota
	MentionPopup
)

// Popup tracks one trigger-driven list.
type Popup struct {
	kind      PopupKind
	items     []Item
	open      bool
	query     string
	trigger   int // grapheme index of the / or @
	end       int // grapheme index just after the query
	dismissed int // trigger index closed by escape, -1 when none
	selected  int
	loading   bool
}

// NewPopup returns a closed popup.
func NewPopup(kind PopupKind) *Popup { return &Popup{kind: kind, dismissed: -1, trigger: -1} }

// Open reports whether the popup is showing.
func (p *Popup) Open() bool { return p.open }

// Query is the text typed after the trigger.
func (p *Popup) Query() string { return p.query }

// Loading reports that a search is pending.
func (p *Popup) Loading() bool { return p.open && p.loading }

// SetLoading marks a pending search.
func (p *Popup) SetLoading(v bool) { p.loading = v }

// SetItems replaces the source list.
func (p *Popup) SetItems(items []Item) {
	p.items = items
	p.loading = false
	p.clamp()
}

// Rows returns the rows to draw: filtered and capped, or a single empty-state row.
// The mention list is already filtered by the Core and is only capped.
func (p *Popup) Rows() (rows []Item, empty bool) {
	if p.kind == MentionPopup {
		rows = p.items
		if len(rows) > PopupLimit {
			rows = rows[:PopupLimit]
		}
	} else {
		rows = Filter(p.items, p.query, PopupLimit)
	}
	if len(rows) == 0 {
		return []Item{{Name: EmptyRowText}}, true
	}
	return rows, false
}

func (p *Popup) clamp() {
	rows, empty := p.Rows()
	if empty || p.selected >= len(rows) {
		p.selected = 0
	}
}

// Move shifts the selection by delta, wrapping.
func (p *Popup) Move(delta int) {
	rows, empty := p.Rows()
	if empty {
		return
	}
	p.selected = ((p.selected+delta)%len(rows) + len(rows)) % len(rows)
}

// Index is the position of the highlighted row in Rows.
func (p *Popup) Index() int { return p.selected }

// Selected returns the highlighted item, if there is a real one.
func (p *Popup) Selected() (Item, bool) {
	rows, empty := p.Rows()
	if empty {
		return Item{}, false
	}
	return rows[p.selected], true
}

// Dismiss closes the popup until its trigger changes (escape).
func (p *Popup) Dismiss() {
	if p.open {
		p.dismissed = p.trigger
	}
	p.open = false
}

func isSpace(g string) bool { return strings.TrimSpace(g) == "" }

// Update re-evaluates the popup from the text and cursor (grapheme index). It returns
// true when the popup is open afterwards. Deleting the trigger closes it.
func (p *Popup) Update(text string, cursor int) bool {
	gs := split(text)
	if cursor > len(gs) {
		cursor = len(gs)
	}
	trig := -1
	switch p.kind {
	case SlashPopup:
		if len(gs) > 0 && gs[0] == "/" && cursor >= 1 {
			trig = 0
			for _, g := range gs[1:cursor] {
				if isSpace(g) {
					trig = -1
					break
				}
			}
		}
	case MentionPopup:
		for i := cursor - 1; i >= 0; i-- {
			if isSpace(gs[i]) {
				break
			}
			if gs[i] == "@" {
				if i == 0 || isSpace(gs[i-1]) {
					trig = i
				}
				break
			}
		}
	}
	if trig < 0 {
		p.open, p.dismissed, p.trigger, p.query, p.loading = false, -1, -1, "", false
		return false
	}
	if p.dismissed == trig {
		p.open = false
		return false
	}
	p.dismissed = -1
	p.open, p.trigger, p.end = true, trig, cursor
	p.query = strings.Join(gs[trig+1:cursor], "")
	p.clamp()
	return true
}

// Accept applies the selected item to in: a slash pick replaces the typed command with
// "/name ", a mention pick replaces "@query" with a mention chip. It closes the popup.
func (p *Popup) Accept(in *Input) bool {
	it, ok := p.Selected()
	if !p.open || !ok {
		return false
	}
	var err error
	switch p.kind {
	case SlashPopup:
		err = in.replaceRange(p.trigger, p.end, "/"+it.Name+" ", nil)
	case MentionPopup:
		if it.Kind == DirKind {
			// A directory row is plain text `@<dir>/` that keeps the completion going.
			err = in.replaceRange(p.trigger, p.end, "@"+it.Name, nil)
			break
		}
		if it.Kind == "file" {
			defer RecordPath(it.Name) // Requirement 22.73
		}
		if it.Kind == "file" && !CurrentOptions().FileContext {
			// Plain path text, no chip and no file part (Requirement 21.59).
			err = in.replaceRange(p.trigger, p.end, "@"+it.Name+" ", nil)
			break
		}
		err = in.replaceRange(p.trigger, p.end, "", &Chip{Kind: ChipMention, Label: it.Name, TargetKind: it.Kind})
	}
	p.open, p.dismissed = false, -1
	return err == nil
}

// Clock schedules a function after a delay. The returned stop reports whether it
// prevented the call.
type Clock interface {
	AfterFunc(d time.Duration, f func()) (stop func() bool)
}

// RealClock is the wall-clock Clock.
type RealClock struct{}

// AfterFunc implements Clock.
func (RealClock) AfterFunc(d time.Duration, f func()) func() bool {
	return time.AfterFunc(d, f).Stop
}

// Finder looks up files for a query. It must return when ctx is cancelled.
type Finder interface {
	Find(ctx context.Context, query string) ([]Item, error)
}

// Searcher debounces file lookups and cancels the one in flight when a new query arrives.
type Searcher struct {
	clock  Clock
	finder Finder
	// Deliver receives results of the latest query only.
	deliver func(query string, items []Item, err error)

	mu     sync.Mutex
	gen    int
	stop   func() bool
	cancel context.CancelFunc
}

// NewSearcher builds a Searcher; deliver is called off the caller's goroutine.
func NewSearcher(clock Clock, finder Finder, deliver func(query string, items []Item, err error)) *Searcher {
	return &Searcher{clock: clock, finder: finder, deliver: deliver}
}

// Query schedules a search 50 ms from now, dropping any pending or running search.
func (s *Searcher) Query(query string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancelLocked()
	s.gen++
	gen := s.gen
	s.stop = s.clock.AfterFunc(MentionDebounce, func() { s.run(gen, query) })
}

// Cancel drops any pending or running search.
func (s *Searcher) Cancel() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancelLocked()
	s.gen++
}

func (s *Searcher) cancelLocked() {
	if s.stop != nil {
		s.stop()
		s.stop = nil
	}
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
}

func (s *Searcher) run(gen int, query string) {
	s.mu.Lock()
	if gen != s.gen {
		s.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.mu.Unlock()
	items, err := s.finder.Find(ctx, query)
	s.mu.Lock()
	current := gen == s.gen && ctx.Err() == nil
	s.mu.Unlock()
	cancel()
	if current {
		s.deliver(query, items, err)
	}
}

// MergeMentions combines file results with agents matching query, capped at PopupLimit.
func MergeMentions(files []Item, agents []Item, query string) []Item {
	out := append([]Item(nil), files...)
	out = append(out, Filter(agents, query, PopupLimit)...)
	if len(out) > PopupLimit {
		out = out[:PopupLimit]
	}
	return out
}
