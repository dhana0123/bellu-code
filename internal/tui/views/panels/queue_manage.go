package panels

import (
	"fmt"
	"sort"
	"strings"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// Effects of the Queue_Panel management (Requirements 21.55 and 21.56). The
// app registers a handler for each in Runner.Custom.
const (
	// EffQueueMove moves a pending item. Args: session_id, item_id, dir (up or down).
	EffQueueMove store.EffectKind = "panel_queue_move"
	// EffQueueCancel cancels a pending item. Args: session_id, item_id.
	EffQueueCancel store.EffectKind = "panel_queue_cancel"
)

// QueueRows is the most rows the Queue_Panel lists (Requirement 21.54).
const QueueRows = 20

// Operations named in a QueueResult.
const (
	QueueOpMove   = "move"
	QueueOpCancel = "cancel"
)

// QueueResult is the answer of EffQueueMove and EffQueueCancel.
//
// A confirmed move carries the list as the Core returns it in Items with
// HasItems set. A confirmed cancel has neither Err nor HasItems; the panel
// removes the row. A failed request has Err (the Core message) and leaves the
// list as it was, except that when the Core said the item was already sent
// (Sent) HasItems is set with the refreshed list, or the panel asks for a
// reload when that read failed.
type QueueResult struct {
	dialogs.Msg
	SessionID string
	ItemID    string
	Op        string
	Items     []api.InboxItem
	HasItems  bool
	Sent      bool
	Err       string
}

// QueueManage is the Queue_Panel with the move and cancel keys.
type QueueManage struct {
	*Panel
	items   []api.InboxItem // pending prompts in the order the Core returns them
	confirm string          // id of the item waiting for the cancel confirmation
	busy    string          // id of the item a request is out for
	follow  string          // id the cursor follows after a refreshed list
}

var (
	_ dialogs.Dialog  = (*QueueManage)(nil)
	_ dialogs.Updater = (*QueueManage)(nil)
)

const queueHint = "alt+up/down move  x cancel  r reload  esc close"

// NewQueueManage creates the Queue_Panel of Requirements 21.54 to 21.57. It
// replaces NewQueue where the app registers the panels.
func NewQueueManage(session string, prof theme.Profile) *QueueManage {
	p := newPanel(KindQueue, "Queued prompts", session, prof)
	p.empty = NoQueue
	p.hint = queueHint
	q := &QueueManage{Panel: p}
	p.apply = func(_ *Panel, _ string, data any) {
		items, _ := data.([]api.InboxItem)
		q.setItems(items)
	}
	p.request("list", "the queued prompts")
	return q
}

// PendingItems returns the pending prompts of an inbox in the Core's queue
// order, which is the order of their sequence numbers; a move swaps the
// numbers of two neighbours.
func PendingItems(items []api.InboxItem) []api.InboxItem {
	var out []api.InboxItem
	for _, it := range items {
		if it.Status == "pending" && (it.Kind == "" || it.Kind == "prompt") {
			out = append(out, it)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return out
}

func (q *QueueManage) setItems(items []api.InboxItem) {
	q.items = PendingItems(items)
	q.confirm, q.busy = "", ""
	q.rebuild()
	if q.follow != "" {
		for i, it := range q.items {
			if it.ID == q.follow && i < QueueRows {
				q.cursor = i
			}
		}
		q.follow = ""
	}
	q.clamp()
}

func (q *QueueManage) rebuild() {
	q.rows = nil
	for i, it := range q.items {
		if i == QueueRows {
			break
		}
		q.rows = append(q.rows, row{text: queueLine(i+1, it), data: it})
	}
	if hidden := len(q.items) - QueueRows; hidden > 0 {
		q.rows = append(q.rows, row{text: fmt.Sprintf("    +%d more", hidden)})
	}
}

// queueLine is the row of an item: its position, the first line of its text
// and its delivery.
func queueLine(pos int, it api.InboxItem) string {
	first := strings.TrimSpace(it.Text)
	if i := strings.IndexByte(first, '\n'); i >= 0 {
		first = strings.TrimSpace(first[:i])
	}
	d := it.Delivery
	if d == "" {
		d = "queue"
	}
	return fmt.Sprintf("%2d. %s  [%s]", pos, first, d)
}

// Items returns the ids of the listed items in order, for tests.
func (q *QueueManage) Items() []string {
	out := make([]string, len(q.items))
	for i, it := range q.items {
		out[i] = it.ID
	}
	return out
}

// Confirming reports whether the cancel confirmation is shown.
func (q *QueueManage) Confirming() bool { return q.confirm != "" }

// current returns the item under the cursor and its index.
func (q *QueueManage) current() (api.InboxItem, int, bool) {
	if q.cursor < 0 || q.cursor >= len(q.rows) || q.cursor >= len(q.items) || q.cursor >= QueueRows {
		return api.InboxItem{}, 0, false
	}
	return q.items[q.cursor], q.cursor, true
}

// Key implements dialogs.Dialog.
func (q *QueueManage) Key(k dialogs.Key) dialogs.Result {
	if q.confirm != "" {
		id := q.confirm
		q.confirm, q.hint = "", queueHint
		if k.Is("y") || k.Is("enter") {
			q.busy, q.err = id, ""
			q.effect(EffQueueCancel, "session_id", q.session, "item_id", id)
		}
		return dialogs.Result{}
	}
	switch {
	case k.Is("alt+up"), k.Is("u"):
		q.move(-1)
		return dialogs.Result{}
	case k.Is("alt+down"), k.Is("d"):
		q.move(1)
		return dialogs.Result{}
	case k.Is("x"), k.Is("delete"):
		if it, _, ok := q.current(); ok && q.busy == "" {
			q.confirm = it.ID
			q.hint = "Cancel this queued prompt?  y confirm  any other key keeps it"
		}
		return dialogs.Result{}
	}
	return q.Panel.Key(k)
}

// move sends one move request. At the first or last position nothing is sent.
func (q *QueueManage) move(dir int) {
	it, i, ok := q.current()
	if !ok || q.busy != "" || i+dir < 0 || i+dir >= len(q.items) {
		return
	}
	d := api.MoveUp
	if dir > 0 {
		d = api.MoveDown
	}
	q.busy, q.err, q.follow = it.ID, "", it.ID
	q.effect(EffQueueMove, "session_id", q.session, "item_id", it.ID, "dir", d)
}

// Update implements dialogs.Updater.
func (q *QueueManage) Update(msg any) dialogs.Result {
	r, ok := msg.(QueueResult)
	if !ok {
		return q.Panel.Update(msg)
	}
	if r.SessionID != q.session {
		return dialogs.Result{}
	}
	q.busy = ""
	switch {
	case r.Err != "" && !r.Sent:
		q.follow = ""
		q.err = r.Err
	case r.Sent && !r.HasItems:
		q.err = r.Err
		q.request("list", "the queued prompts")
	case r.HasItems:
		q.err = ""
		if r.Sent {
			q.err, q.follow = r.Err, ""
		}
		q.setItems(r.Items)
	case r.Op == QueueOpCancel:
		q.err = ""
		q.removeItem(r.ItemID)
	}
	return dialogs.Result{}
}

func (q *QueueManage) removeItem(id string) {
	for i, it := range q.items {
		if it.ID == id {
			q.items = append(q.items[:i:i], q.items[i+1:]...)
			break
		}
	}
	q.rebuild()
	q.clamp()
}
