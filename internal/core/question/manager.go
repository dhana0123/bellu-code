// Package question holds the questions a turn puts to the user and blocks
// each one until the user answers it, dismisses it, or the turn ends.
// Pending questions live in memory only.
package question

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"

	"github.com/dhana0123/bellu-code/internal/core/event"
)

// Event types published on the Event_Stream.
const (
	EventAsked   = event.TypeQuestionAsked
	EventReplied = event.TypeQuestionReplied
)

// Request kinds.
const (
	KindQuestion  = "question"
	KindWebsearch = "websearch"
)

// Limits of one request.
const (
	MaxItems   = 4
	MaxOptions = 8
	MaxHeader  = 30
	// MaxAnswer bounds each typed answer and a dismissal message, in
	// characters.
	MaxAnswer = 4000
)

var (
	// ErrNotFound means the question is unknown or already settled.
	ErrNotFound = errors.New("question not found")
	// ErrBadReply means a reply does not fit the question: the number of
	// answer lists differs from the number of items, or a text is too long.
	ErrBadReply = errors.New("question reply does not match the question")
	// ErrBadRequest means a request breaks the item or option limits.
	ErrBadRequest = errors.New("question request is not valid")
	// ErrDismissed means the user dismissed the question without a message,
	// or the asking context ended. The turn ends like a plain reject.
	ErrDismissed = errors.New("the user dismissed the question")
)

// DismissedWithMessage is returned by Ask when the user dismissed the
// question and wrote a message; the message goes back to the model.
type DismissedWithMessage struct{ Message string }

func (e *DismissedWithMessage) Error() string { return e.Message }

// Option is one choice of an item.
type Option struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// Item is one question of a request.
type Item struct {
	Header   string   `json:"header"`
	Text     string   `json:"text"`
	Options  []Option `json:"options"`
	Multiple bool     `json:"multiple"`
}

// Request is a pending question. Its JSON form is the payload of
// question.asked.
type Request struct {
	ID        string `json:"id"`
	SessionID string `json:"session_id"`
	// CallID is the tool call that asked; empty for websearch consent.
	CallID string `json:"call_id,omitempty"`
	Kind   string `json:"kind"`
	Items  []Item `json:"items"`
}

// Reply holds one answer list per item. Any typed text is accepted, not
// only option labels; an empty list means the item was left unanswered.
type Reply struct {
	Answers [][]string `json:"answers"`
}

// Replied is the payload of question.replied.
type Replied struct {
	ID        string     `json:"id"`
	SessionID string     `json:"session_id"`
	Dismissed bool       `json:"dismissed"`
	Message   string     `json:"message,omitempty"`
	Answers   [][]string `json:"answers,omitempty"`
}

type outcome struct {
	reply   Reply
	err     error
	replied Replied
}

type pending struct {
	req  Request
	done chan outcome
}

// Manager keeps the pending questions.
type Manager struct {
	bus *event.Bus

	mu      sync.Mutex
	pending map[string]*pending
	order   []string
}

// New returns a manager that publishes on bus (which may be nil).
func New(bus *event.Bus) *Manager {
	return &Manager{bus: bus, pending: map[string]*pending{}}
}

// Validate checks the item and option limits of a request.
func Validate(items []Item) error {
	if len(items) < 1 || len(items) > MaxItems {
		return fmt.Errorf("%w: %d items, want 1 to %d", ErrBadRequest, len(items), MaxItems)
	}
	for i, it := range items {
		if n := len([]rune(it.Header)); n > MaxHeader {
			return fmt.Errorf("%w: item %d header has %d characters, at most %d", ErrBadRequest, i+1, n, MaxHeader)
		}
		if it.Text == "" {
			return fmt.Errorf("%w: item %d has no text", ErrBadRequest, i+1)
		}
		if len(it.Options) > MaxOptions {
			return fmt.Errorf("%w: item %d has %d options, at most %d", ErrBadRequest, i+1, len(it.Options), MaxOptions)
		}
	}
	return nil
}

// Ask publishes question.asked and blocks until the question is answered or
// dismissed, or ctx ends. A context end counts as a dismissal without a
// message (use context.WithTimeout for a time limit). The request's ID is
// filled in when empty; Kind defaults to KindQuestion.
func (m *Manager) Ask(ctx context.Context, r Request) (Reply, error) {
	if err := Validate(r.Items); err != nil {
		return Reply{}, err
	}
	if r.ID == "" {
		r.ID = newID()
	}
	if r.Kind == "" {
		r.Kind = KindQuestion
	}
	r.Items = cloneItems(r.Items)
	if ctx.Err() != nil {
		return Reply{}, ErrDismissed
	}
	p := &pending{req: r, done: make(chan outcome, 1)}
	m.mu.Lock()
	if _, dup := m.pending[r.ID]; dup {
		m.mu.Unlock()
		return Reply{}, fmt.Errorf("%w: duplicate id %s", ErrBadRequest, r.ID)
	}
	m.pending[r.ID] = p
	m.order = append(m.order, r.ID)
	m.mu.Unlock()

	m.publish(EventAsked, r)

	select {
	case o := <-p.done:
		return o.reply, o.err
	case <-ctx.Done():
		m.mu.Lock()
		if m.take(r.ID) == nil {
			// An answer won the race; honour it.
			m.mu.Unlock()
			o := <-p.done
			return o.reply, o.err
		}
		m.mu.Unlock()
		m.publish(EventReplied, Replied{ID: r.ID, SessionID: r.SessionID, Dismissed: true})
		return Reply{}, ErrDismissed
	}
}

// Answer settles a pending question with the user's answers. It returns
// ErrNotFound for an unknown id and ErrBadReply when the number of answer
// lists differs from the number of items or a text exceeds MaxAnswer; then
// nothing changes.
func (m *Manager) Answer(id string, r Reply) error {
	m.mu.Lock()
	p, ok := m.pending[id]
	if !ok {
		m.mu.Unlock()
		return ErrNotFound
	}
	if len(r.Answers) != len(p.req.Items) {
		m.mu.Unlock()
		return fmt.Errorf("%w: %d answer lists for %d items", ErrBadReply, len(r.Answers), len(p.req.Items))
	}
	for _, list := range r.Answers {
		for _, a := range list {
			if len([]rune(a)) > MaxAnswer {
				m.mu.Unlock()
				return fmt.Errorf("%w: an answer is longer than %d characters", ErrBadReply, MaxAnswer)
			}
		}
	}
	m.take(id)
	m.mu.Unlock()
	answers := make([][]string, len(r.Answers))
	for i, list := range r.Answers {
		answers[i] = append([]string{}, list...)
	}
	rep := Replied{ID: id, SessionID: p.req.SessionID, Answers: answers}
	p.done <- outcome{reply: Reply{Answers: answers}}
	m.publish(EventReplied, rep)
	return nil
}

// Dismiss settles a pending question without answers. With an empty message
// Ask returns ErrDismissed; otherwise it returns a *DismissedWithMessage. A
// message longer than MaxAnswer returns ErrBadReply.
func (m *Manager) Dismiss(id, message string) error {
	if len([]rune(message)) > MaxAnswer {
		return fmt.Errorf("%w: the message is longer than %d characters", ErrBadReply, MaxAnswer)
	}
	m.mu.Lock()
	p := m.take(id)
	m.mu.Unlock()
	if p == nil {
		return ErrNotFound
	}
	var err error = ErrDismissed
	if message != "" {
		err = &DismissedWithMessage{Message: message}
	}
	p.done <- outcome{err: err}
	m.publish(EventReplied, Replied{ID: id, SessionID: p.req.SessionID, Dismissed: true, Message: message})
	return nil
}

// Get returns a pending question.
func (m *Manager) Get(id string) (Request, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.pending[id]
	if !ok {
		return Request{}, false
	}
	return p.req, true
}

// List returns the pending questions, oldest first. A non-empty sessionID
// limits the result to that session.
func (m *Manager) List(sessionID string) []Request {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Request, 0, len(m.order))
	for _, id := range m.order {
		if p := m.pending[id]; sessionID == "" || p.req.SessionID == sessionID {
			out = append(out, p.req)
		}
	}
	return out
}

// take removes a pending question. The caller holds m.mu.
func (m *Manager) take(id string) *pending {
	p, ok := m.pending[id]
	if !ok {
		return nil
	}
	delete(m.pending, id)
	for i, v := range m.order {
		if v == id {
			m.order = append(m.order[:i], m.order[i+1:]...)
			break
		}
	}
	return p
}

func (m *Manager) publish(typ string, v any) {
	if m.bus != nil {
		_, _ = m.bus.PublishJSON(typ, v)
	}
}

func cloneItems(items []Item) []Item {
	out := make([]Item, len(items))
	for i, it := range items {
		it.Options = append([]Option{}, it.Options...)
		out[i] = it
	}
	return out
}

func newID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return "que_" + hex.EncodeToString(b[:])
}
