package store

// Tab navigation state of Requirement 21.6 to 21.10: Unread_Marks, Tab_History
// and a copy of the open Session_Tabs, so that layout slots (which see only the
// State) can draw the tab strip. Every method returns a copy and leaves the
// receiver unchanged, so the reducer stays pure.

// UnreadKind is the kind of an Unread_Mark.
type UnreadKind string

// Unread_Mark kinds. Activity is drawn in the primary token, error in the
// error token.
const (
	UnreadNone     UnreadKind = ""
	UnreadActivity UnreadKind = "activity"
	UnreadError    UnreadKind = "error"
)

// MaxTabHistory is the most entries Tab_History holds (Requirement 21.9).
const MaxTabHistory = 50

// TabNav is the tab navigation state.
type TabNav struct {
	// Unread maps a session id to its Unread_Mark.
	Unread map[string]UnreadKind
	// History is the Tab_History, oldest first; Pos indexes the current entry.
	History []string
	Pos     int
	// Items and Active copy the open Session_Tabs (ids in tab order, active
	// index or -1), kept by the root whenever a tab is activated.
	Items  []string
	Active int
}

// Kind returns the Unread_Mark of id, UnreadNone when it has none.
func (n TabNav) Kind(id string) UnreadKind { return n.Unread[id] }

// Mark returns n with an Unread_Mark of kind k on id. An error mark is not
// replaced by an activity mark.
func (n TabNav) Mark(id string, k UnreadKind) TabNav {
	if id == "" || k == UnreadNone || (n.Unread[id] == UnreadError && k == UnreadActivity) || n.Unread[id] == k {
		return n
	}
	m := make(map[string]UnreadKind, len(n.Unread)+1)
	for a, b := range n.Unread {
		m[a] = b
	}
	m[id] = k
	n.Unread = m
	return n
}

// Clear returns n without the Unread_Mark of id (Requirement 21.7).
func (n TabNav) Clear(id string) TabNav {
	if _, ok := n.Unread[id]; !ok {
		return n
	}
	m := make(map[string]UnreadKind, len(n.Unread))
	for a, b := range n.Unread {
		if a != id {
			m[a] = b
		}
	}
	n.Unread = m
	return n
}

func (n TabNav) cur() (string, bool) {
	if n.Pos < 0 || n.Pos >= len(n.History) {
		return "", false
	}
	return n.History[n.Pos], true
}

// Record returns n with id appended to the Tab_History (Requirement 21.9). It
// discards the entries after the current position, appends nothing when the
// current entry already is id, and drops the oldest entry past MaxTabHistory.
func (n TabNav) Record(id string) TabNav {
	if id == "" {
		return n
	}
	if len(n.History) == 0 {
		n.History, n.Pos = []string{id}, 0
		return n
	}
	pos := min(max(n.Pos, 0), len(n.History)-1)
	if n.History[pos] == id {
		n.Pos = pos
		return n
	}
	h := append(append(make([]string, 0, pos+2), n.History[:pos+1]...), id)
	if len(h) > MaxTabHistory {
		h = h[len(h)-MaxTabHistory:]
	}
	n.History, n.Pos = h, len(h)-1
	return n
}

// Back returns n moved to the closest earlier entry whose tab is open and is
// not cur, and that entry's tab id (Requirement 21.10). ok is false and n is
// unchanged when there is none.
func (n TabNav) Back(open func(string) bool, cur string) (TabNav, string, bool) {
	return n.step(-1, open, cur)
}

// Forward is Back toward newer entries.
func (n TabNav) Forward(open func(string) bool, cur string) (TabNav, string, bool) {
	return n.step(1, open, cur)
}

func (n TabNav) step(d int, open func(string) bool, cur string) (TabNav, string, bool) {
	if _, ok := n.cur(); !ok {
		return n, "", false
	}
	for i := n.Pos + d; i >= 0 && i < len(n.History); i += d {
		if id := n.History[i]; id != cur && open(id) {
			n.Pos = i
			return n, id, true
		}
	}
	return n, "", false
}

// NextUnread returns the id of the first tab with an Unread_Mark after the
// active index (dir > 0) or before it (dir < 0), wrapping at the ends
// (Requirement 21.8). ok is false when no tab has a mark.
func NextUnread(n TabNav, tabs []string, active, dir int) (string, bool) {
	c := len(tabs)
	if c == 0 || len(n.Unread) == 0 {
		return "", false
	}
	if dir >= 0 {
		dir = 1
	} else {
		dir = -1
	}
	base := active
	if base < 0 || base >= c {
		base = -1
		if dir < 0 {
			base = 0
		}
	}
	for i := 1; i <= c; i++ {
		id := tabs[((base+dir*i)%c+c)%c]
		if n.Unread[id] != UnreadNone {
			return id, true
		}
	}
	return "", false
}

// WithTabs returns n with a copy of the open tabs.
func (n TabNav) WithTabs(items []string, active int) TabNav {
	n.Items, n.Active = append([]string(nil), items...), active
	return n
}

func init() {
	RegisterReducer("tabs.unread", reduceTabUnread)
}

// reduceTabUnread gives a Session_Tab that is not shown an Unread_Mark when it
// receives session.idle (activity) or session.error (error), and keeps the
// shown tab free of marks (Requirements 21.6 and 21.7).
func reduceTabUnread(s State, m Msg) (State, []Effect) {
	shown := ""
	if s.Route.Kind == RouteSession {
		shown = s.Route.SessionID
	}
	switch v := m.(type) {
	case SessionIdle:
		if id := v.Data.SessionID; id != shown {
			s.TabNav = s.TabNav.Mark(id, UnreadActivity)
		}
	case SessionError:
		if id := v.Data.SessionID; id != shown {
			s.TabNav = s.TabNav.Mark(id, UnreadError)
		}
	}
	if shown != "" {
		s.TabNav = s.TabNav.Clear(shown)
	}
	return s, nil
}
