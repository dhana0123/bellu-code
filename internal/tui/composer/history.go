package composer

// HistoryStore is the part of statefiles.Store the history uses.
type HistoryStore interface {
	History(project string) []string
	AddHistory(project, prompt string)
}

// History navigates the recent prompts of one project. Prompts are ordered
// oldest first; the cursor sits one past the newest entry while the user is
// not browsing.
type History struct {
	store   HistoryStore
	project string
	items   []string
	pos     int
	saved   string
}

// NewHistory loads the history of a project.
func NewHistory(store HistoryStore, project string) *History {
	h := &History{store: store, project: project}
	h.reload()
	return h
}

func (h *History) reload() {
	h.items = h.store.History(h.project)
	h.pos = len(h.items)
	h.saved = ""
}

// Add records a submitted prompt and resets navigation.
func (h *History) Add(prompt string) {
	h.store.AddHistory(h.project, prompt)
	h.reload()
}

// Previous returns the next older prompt. current is the input now shown; it
// is remembered on the first step so Next can return to it. When no older
// prompt exists, ok is false and the input stays as it is.
func (h *History) Previous(current string) (text string, ok bool) {
	if h.pos == 0 {
		return current, false
	}
	if h.pos == len(h.items) {
		h.saved = current
	}
	h.pos--
	return h.items[h.pos], true
}

// Next returns the next newer prompt, or the input saved before browsing
// began once the newest prompt is passed. When the user is not browsing, ok is
// false and the input stays as it is.
func (h *History) Next(current string) (text string, ok bool) {
	if h.pos >= len(h.items) {
		return current, false
	}
	h.pos++
	if h.pos == len(h.items) {
		return h.saved, true
	}
	return h.items[h.pos], true
}
