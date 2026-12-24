package agent

import (
	"context"
	"errors"
	"log/slog"

	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/hook"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// Submitted identifies a stored prompt.
type Submitted struct {
	InboxID string
	// MessageID and TurnID are set when the item started a turn at once.
	MessageID string
	TurnID    string
}

// Submit is the single entry for prompts. It commits a staged revert, stores
// the prompt as a pending Inbox item (delivery defaults to steer) and wakes
// the Runner: an idle Runner starts a turn from the oldest pending item,
// steer items first; a running turn takes steer items at its next step
// boundary and queued items after it completes. Submit never answers
// ErrBusy. The turn is not bound to ctx; use Abort to stop it.
func (r *Runner) Submit(ctx context.Context, in PromptInput, delivery string) (Submitted, error) {
	if delivery == "" {
		delivery = session.DeliverySteer
	}
	if r.d.Hooks.Has(hook.Prompt) {
		// Prompt hooks may rewrite the text and the delivery; they run
		// before r.mu is taken.
		edit := &hook.PromptEdit{Text: in.Text, Delivery: delivery}
		_ = r.d.Hooks.Fire(ctx, &hook.Event{Point: hook.Prompt, SessionID: r.d.SessionID, Agent: in.Agent.Name, Prompt: edit})
		in.Text = edit.Text
		if edit.Delivery == session.DeliverySteer || edit.Delivery == session.DeliveryQueue {
			delivery = edit.Delivery
		}
	}
	// r.mu is held from the store write to the wake-up, so the input of the
	// item is known before any turn can pick the item up.
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.t == nil {
		// A session another live process runs takes no prompt here.
		if err := r.checkClaimLocked(ctx); err != nil {
			return Submitted{}, err
		}
		// A running turn never has a staged revert (revert needs an idle
		// session), so only an idle Runner commits one.
		if err := r.commitRevertLocked(ctx); err != nil {
			return Submitted{}, err
		}
	}
	// A new prompt stops a background summary that still runs.
	r.cancelPrecompute()
	it, err := r.d.Store.AddInbox(ctx, session.InboxItem{
		SessionID: r.d.SessionID, Kind: session.InboxPrompt, Delivery: delivery, Synthetic: in.Synthetic,
		Text: in.Text, Agent: in.Agent.Name, Refs: in.Refs, ReasoningEffort: string(in.Reasoning),
		Notice: in.Notice,
	})
	if err != nil {
		return Submitted{}, err
	}
	if r.inputs == nil {
		r.inputs = map[string]PromptInput{}
	}
	r.inputs[it.ID] = in
	r.last, r.hasLast = in, true
	out := Submitted{InboxID: it.ID}
	if r.t != nil {
		return out, nil
	}
	t, from, err := r.startNextLocked()
	if errors.Is(err, session.ErrClaimed) {
		// Another process claimed the session meanwhile: the prompt is
		// withdrawn so that process does not pick it up.
		_, _ = r.d.Store.CancelInbox(context.Background(), it.ID)
		delete(r.inputs, it.ID)
		return Submitted{}, err
	}
	if err != nil {
		return out, err
	}
	if t != nil && from == it.ID {
		out.MessageID, out.TurnID = t.userMsg, t.id
	}
	return out, nil
}

// Start submits in with the default delivery (steer) and returns the turn
// it started, if any. It never answers ErrBusy: while a turn runs, the
// prompt waits in the Inbox and TurnInfo is empty.
func (r *Runner) Start(ctx context.Context, in PromptInput) (TurnInfo, error) {
	s, err := r.Submit(ctx, in, "")
	return TurnInfo{MessageID: s.MessageID, TurnID: s.TurnID}, err
}

// Wake starts a turn from the pending Inbox items when no turn runs, e.g.
// after Unrevert. It does nothing while a turn runs.
func (r *Runner) Wake() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.t != nil {
		return nil
	}
	_, _, err := r.startNextLocked()
	return err
}

// Compact stores a manual compaction request as a pending Inbox item of
// kind compact (delivery defaults to steer) and wakes the Runner, like
// Submit: an idle Runner commits a staged revert and runs the compaction as
// a turn of its own; a running turn runs a steer item at its next step
// boundary and a queued item after it completes. in gives the model of the
// compaction.
func (r *Runner) Compact(ctx context.Context, in PromptInput, delivery string) (Submitted, error) {
	if delivery == "" {
		delivery = session.DeliverySteer
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.t == nil {
		if err := r.checkClaimLocked(ctx); err != nil {
			return Submitted{}, err
		}
		if err := r.commitRevertLocked(ctx); err != nil {
			return Submitted{}, err
		}
	}
	it, err := r.d.Store.AddInbox(ctx, session.InboxItem{
		SessionID: r.d.SessionID, Kind: session.InboxCompact, Delivery: delivery, Agent: in.Agent.Name,
	})
	if err != nil {
		return Submitted{}, err
	}
	if r.inputs == nil {
		r.inputs = map[string]PromptInput{}
	}
	in.Text = ""
	r.inputs[it.ID] = in
	out := Submitted{InboxID: it.ID}
	if r.t != nil {
		return out, nil
	}
	t, from, err := r.startNextLocked()
	if errors.Is(err, session.ErrClaimed) {
		_, _ = r.d.Store.CancelInbox(context.Background(), it.ID)
		delete(r.inputs, it.ID)
		return Submitted{}, err
	}
	if err != nil {
		return out, err
	}
	if t != nil && from == it.ID {
		out.MessageID, out.TurnID = t.userMsg, t.id
	}
	return out, nil
}

// nextItem picks the item that starts the next turn: the oldest pending
// steer item, else the oldest pending queued item. Prompts and compaction
// requests are picked alike.
func nextItem(items []session.InboxItem) (session.InboxItem, bool) {
	var queued *session.InboxItem
	for i := range items {
		it := &items[i]
		if it.Delivery == session.DeliverySteer {
			return *it, true
		}
		if queued == nil {
			queued = it
		}
	}
	if queued != nil {
		return *queued, true
	}
	return session.InboxItem{}, false
}

// startNextLocked delivers the next pending item as the user message of a
// new turn, publishes turn.started and runs the turn. It returns a nil turn
// when nothing is pending. The caller holds r.mu and r.t is nil.
func (r *Runner) startNextLocked() (*turn, string, error) {
	for {
		items, err := r.d.Store.PendingInbox(context.Background(), r.d.SessionID)
		if err != nil {
			return nil, "", err
		}
		it, ok := nextItem(items)
		if !ok {
			return nil, "", nil
		}
		t, from, err := r.beginLocked([]session.InboxItem{it}, nil)
		if errors.Is(err, session.ErrNotPending) {
			continue // cancelled or delivered meanwhile: pick again
		}
		return t, from, err
	}
}

// beginLocked starts a turn whose first user messages are items, delivered
// in order; the first delivered item is the user message that starts the
// turn. With no items the turn runs on the current history and adds no user
// message. The settings are those submitted with the first item, else
// fallback, else the latest prompt; with none of them no turn starts. It
// returns session.ErrNotPending when every item was taken meanwhile. The
// transaction that starts the turn also takes the claim and settles what an
// interrupted turn left open (session.ErrClaimed when another live process
// holds the claim). The caller holds r.mu and r.t is nil.
func (r *Runner) beginLocked(items []session.InboxItem, fallback *PromptInput) (*turn, string, error) {
	var in PromptInput
	switch {
	case len(items) > 0 && hasInput(r.inputs, items[0].ID):
		in = r.inputs[items[0].ID]
	case fallback != nil:
		in = *fallback
	case r.hasLast:
		// Stored by another path (or before a restart): the item's text
		// with the settings of the latest prompt.
		in = r.last
	default:
		return nil, "", nil
	}
	if len(items) > 0 && !hasInput(r.inputs, items[0].ID) {
		// The settings come from elsewhere; the effort is the item's own.
		in.Reasoning = provider.Effort(items[0].ReasoningEffort)
	}
	ctx := context.Background()
	t := &turn{r: r, id: newTurnID(), in: in, done: make(chan struct{})}
	from := ""
	firstPrompt := false
	for _, it := range items {
		msgID := session.NewMessageID()
		var err error
		if from == "" {
			// The first item starts the turn: claim, settle and deliver.
			err = r.beginTx(ctx, &it, msgID, t.id, in.Agent.Name, r.attachmentsFor(ctx, it))
		} else {
			err = r.deliver(ctx, it, msgID, t.id, in.Agent.Name, r.attachmentsFor(ctx, it))
		}
		if errors.Is(err, session.ErrNotPending) {
			continue
		}
		if err != nil {
			if from == "" {
				return nil, "", err
			}
			break // the delivered items still get their turn
		}
		delete(r.inputs, it.ID)
		if from == "" {
			from, t.userMsg, t.in.Text = it.ID, msgID, it.Text
			t.compactTurn = it.Kind == session.InboxCompact
			firstPrompt = it.Kind == session.InboxPrompt
		}
		if it.Kind == session.InboxCompact {
			t.manual = append(t.manual, it.ID)
		} else {
			t.compactTurn = false
		}
	}
	if len(items) > 0 && from == "" {
		return nil, "", session.ErrNotPending
	}
	if len(items) == 0 {
		if err := r.beginTx(ctx, nil, "", t.id, "", nil); err != nil {
			return nil, "", err
		}
	}
	// Read the title inputs before the turn runs: t.run writes t.in.
	userMsg, text, modelRef := t.userMsg, t.in.Text, t.in.modelRef
	r.launchLocked(t, from)
	if firstPrompt {
		// Titler.Maybe checks that this is the session's first prompt.
		r.d.Titles.Maybe(r.d.SessionID, userMsg, text, modelRef)
	}
	return t, from, nil
}

// launchLocked makes t the running turn, starts its claim heartbeat,
// publishes turn.started (with the inbox id from, when set) and runs it.
// The caller holds r.mu and r.t is nil.
func (r *Runner) launchLocked(t *turn, from string) {
	t.ctx, t.cancel = context.WithCancel(context.Background())
	r.t = t
	r.startBeatLocked()
	if r.d.Bus != nil {
		data := map[string]any{"session_id": r.d.SessionID, "turn_id": t.id, "message_id": t.userMsg}
		if from != "" {
			data["inbox_id"] = from
		}
		_, _ = r.d.Bus.PublishJSON(event.TypeTurnStarted, data)
	}
	go t.run()
}

// attachmentsFor returns the attachment parts an item is delivered with: those
// of its in-memory input, else (after a restart or for an item stored by
// another path) the Refs of the item re-resolved by Deps.ResolveRefs. A failed
// re-resolve is logged and the text is delivered with a short note part. The
// caller holds r.mu.
func (r *Runner) attachmentsFor(ctx context.Context, it session.InboxItem) []session.Part {
	if in, ok := r.inputs[it.ID]; ok {
		return in.Attachments
	}
	if r.d.ResolveRefs == nil || len(it.Refs) == 0 {
		return nil
	}
	parts, err := r.d.ResolveRefs(ctx, r.d.SessionID, it.Refs)
	if err != nil {
		slog.Warn("queued prompt refs could not be resolved", "session", r.d.SessionID, "inbox", it.ID, "error", err)
		note := map[string]any{"text": "[Some attached files could not be loaded when this queued prompt was delivered.]"}
		return []session.Part{{ID: session.NewPartID(), Type: session.PartText, Data: mustJSON(note)}}
	}
	return parts
}

func hasInput(m map[string]PromptInput, id string) bool {
	_, ok := m[id]
	return ok
}

// resumeItems picks what a resume delivers: every pending steer prompt and
// the oldest pending queued prompt, in sequence order. Compaction requests
// are left out: a steer one runs at the first step boundary of the resumed
// turn, a queued one after it completes.
func resumeItems(items []session.InboxItem) []session.InboxItem {
	var out []session.InboxItem
	queued := false
	for _, it := range items {
		if it.Kind != session.InboxPrompt {
			continue
		}
		if it.Delivery == session.DeliveryQueue {
			if queued {
				continue
			}
			queued = true
		}
		out = append(out, it)
	}
	return out
}

// Resume continues an idle session, e.g. after a stop or a failure parked
// its Inbox. It starts a turn that delivers every pending steer prompt and
// the oldest queued prompt; with nothing pending the turn runs one more
// step on the current history without a new user message. in gives the
// settings when the items carry none. It answers ErrBusy while a turn runs
// and ErrNoUserMessage when there is nothing to continue. A staged revert
// is committed first, like for a new prompt.
func (r *Runner) Resume(ctx context.Context, in PromptInput) (Submitted, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.t != nil {
		return Submitted{}, ErrBusy
	}
	if err := r.checkClaimLocked(ctx); err != nil {
		return Submitted{}, err
	}
	if err := r.commitRevertLocked(ctx); err != nil {
		return Submitted{}, err
	}
	for {
		items, err := r.d.Store.PendingInbox(ctx, r.d.SessionID)
		if err != nil {
			return Submitted{}, err
		}
		pick := resumeItems(items)
		if len(pick) == 0 {
			msgs, err := r.d.Store.Messages(ctx, r.d.SessionID)
			if err != nil {
				return Submitted{}, err
			}
			if !hasUser(msgs) {
				return Submitted{}, ErrNoUserMessage
			}
		}
		t, from, err := r.beginLocked(pick, &in)
		if errors.Is(err, session.ErrNotPending) {
			continue // taken meanwhile: pick again
		}
		if err != nil {
			return Submitted{}, err
		}
		return Submitted{InboxID: from, MessageID: t.userMsg, TurnID: t.id}, nil
	}
}

func hasUser(msgs []session.MessageWithParts) bool {
	for _, m := range msgs {
		if m.Message.Role == session.RoleUser {
			return true
		}
	}
	return false
}

// commitRevertLocked commits a staged revert of the idle session. The
// caller holds r.mu and r.t is nil (a running turn never has one).
func (r *Runner) commitRevertLocked(ctx context.Context) error {
	sess, err := r.d.Store.GetSession(ctx, r.d.SessionID)
	if err != nil {
		return err
	}
	if sess.Revert != nil {
		if _, err := r.d.Store.CommitRevert(ctx, r.d.SessionID); err != nil {
			return err
		}
	}
	return nil
}

// deliver turns a pending item into a user message of turnID. A compact
// item becomes a user message without parts.
func (r *Runner) deliver(ctx context.Context, it session.InboxItem, msgID, turnID, agentName string, extra []session.Part) error {
	user, text := r.userMessage(it, msgID, turnID, agentName)
	return r.d.Store.DeliverInbox(ctx, it.ID, user, text, extra...)
}

// userMessage is the user message and text part an item is delivered as.
func (r *Runner) userMessage(it session.InboxItem, msgID, turnID, agentName string) (session.Message, session.Part) {
	if agentName == "" {
		agentName = it.Agent
	}
	var text session.Part
	if it.Kind != session.InboxCompact {
		text = session.Part{ID: session.NewPartID(), Type: session.PartText, Data: mustJSON(map[string]any{"text": it.Text})}
	}
	return session.Message{ID: msgID, SessionID: r.d.SessionID, Role: session.RoleUser, TurnID: turnID, Agent: agentName,
		Synthetic: it.Synthetic, ReasoningEffort: it.ReasoningEffort, Notice: it.Notice}, text
}

// deliverSteer delivers the pending steer items of a running turn as user
// messages, in sequence order. It stops after a compact item, which it adds
// to t.manual so its compaction runs before later items join. It returns
// how many prompts were delivered.
func (t *turn) deliverSteer() (int, error) {
	r := t.r
	ctx := context.Background()
	items, err := r.d.Store.PendingInbox(ctx, r.d.SessionID)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, it := range items {
		if it.Delivery != session.DeliverySteer {
			continue
		}
		r.mu.Lock()
		extra := r.attachmentsFor(ctx, it)
		r.mu.Unlock()
		err := r.deliver(ctx, it, session.NewMessageID(), t.id, t.in.Agent.Name, extra)
		if errors.Is(err, session.ErrNotPending) {
			continue
		}
		if err != nil {
			return n, err
		}
		r.mu.Lock()
		delete(r.inputs, it.ID)
		r.mu.Unlock()
		if it.Kind == session.InboxCompact {
			t.manual = append(t.manual, it.ID)
			return n, nil
		}
		n++
	}
	return n, nil
}
