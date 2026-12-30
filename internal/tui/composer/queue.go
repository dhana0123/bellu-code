package composer

import "errors"

// QueueLimit is the most prompts the queue holds.
const QueueLimit = 20

// ErrQueueFull is returned when the queue already holds QueueLimit prompts.
var ErrQueueFull = errors.New("prompt queue is full (20 queued prompts)")

// Queue lists the prompts submitted while the session is busy, in submission
// order. The Core owns the real queue; this is the Composer's view of it.
type Queue struct {
	items []PromptRequest
}

// Add appends a prompt. On ErrQueueFull nothing changes, and the caller keeps
// the typed text in the input.
func (q *Queue) Add(req PromptRequest) error {
	if len(q.items) >= QueueLimit {
		return ErrQueueFull
	}
	q.items = append(q.items, req)
	return nil
}

// Items returns the queued prompts in submission order.
func (q *Queue) Items() []PromptRequest { return append([]PromptRequest(nil), q.items...) }

// Len is the number of queued prompts.
func (q *Queue) Len() int { return len(q.items) }

// Pop removes and returns the oldest prompt.
func (q *Queue) Pop() (PromptRequest, bool) {
	if len(q.items) == 0 {
		return PromptRequest{}, false
	}
	r := q.items[0]
	q.items = q.items[1:]
	return r, true
}
