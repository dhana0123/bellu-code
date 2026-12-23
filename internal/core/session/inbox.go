package session

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/event"
)

// PrefixInbox is the id prefix of inbox items.
const PrefixInbox = "inb_"

// Inbox deliveries, statuses and kinds.
const (
	DeliverySteer = "steer" // default: join the running turn at its next step boundary
	DeliveryQueue = "queue" // start a turn of its own after the current one completes

	InboxPending   = "pending"
	InboxDelivered = "delivered"
	InboxCancelled = "cancelled"

	InboxPrompt  = "prompt"
	InboxCompact = "compact"
)

// ErrNotPending means an inbox item was already delivered or cancelled.
var ErrNotPending = errors.New("session: inbox item is not pending")

// InboxItem is one prompt or compaction request waiting for a turn.
type InboxItem struct {
	ID          string `json:"id"`
	SessionID   string `json:"session_id"`
	Seq         int64  `json:"seq"`
	Kind        string `json:"kind"`
	Delivery    string `json:"delivery"`
	Text        string `json:"text,omitempty"`
	Agent       string `json:"agent,omitempty"`
	Status      string `json:"status"`
	MessageID   string `json:"message_id,omitempty"`
	TimeCreated int64  `json:"time_created"`
	TimeUpdated int64  `json:"time_updated"`
	// Synthetic marks an item the runtime wrote (a background subagent's
	// result); it is delivered as a synthetic user message.
	Synthetic bool `json:"synthetic,omitempty"`
	// Refs is the JSON of the prompt's skills, agents and files, applied when
	// the item is delivered.
	Refs json.RawMessage `json:"refs,omitempty"`
	// ReasoningEffort is the effort the prompt was sent with; "" for none.
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
	// Notice describes a synthetic item the runtime wrote.
	Notice *Notice `json:"notice,omitempty"`
}

const inboxCols = `id, session_id, seq, kind, delivery, text, agent, status, message_id, time_created, time_updated, synthetic, refs, reasoning_effort, notice`

func scanInbox(r scanner) (InboxItem, error) {
	var (
		it                      InboxItem
		text, agent, mesg, refs sql.NullString
		effort, notice          sql.NullString
	)
	err := r.Scan(&it.ID, &it.SessionID, &it.Seq, &it.Kind, &it.Delivery, &text, &agent, &it.Status, &mesg,
		&it.TimeCreated, &it.TimeUpdated, &it.Synthetic, &refs, &effort, &notice)
	if err != nil {
		return it, err
	}
	it.Text, it.Agent, it.MessageID = text.String, agent.String, mesg.String
	it.ReasoningEffort = effort.String
	if refs.Valid && refs.String != "" {
		it.Refs = json.RawMessage(refs.String)
	}
	if err := decodeJSONCol(notice, &it.Notice); err != nil {
		return it, fmt.Errorf("decode inbox notice: %w", err)
	}
	return it, nil
}

func getInbox(ctx context.Context, q querier, id string) (InboxItem, error) {
	it, err := scanInbox(q.QueryRowContext(ctx, `SELECT `+inboxCols+` FROM session_inbox WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return InboxItem{}, ErrNotFound
	}
	return it, err
}

// GetInbox returns one inbox item in any status, or ErrNotFound.
func (s *Store) GetInbox(ctx context.Context, id string) (InboxItem, error) {
	it, err := getInbox(ctx, s.db, id)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return InboxItem{}, wrapStorage(err)
	}
	return it, err
}

func inboxEvent(typ string, it InboxItem) pending {
	return pending{typ, map[string]any{"item": it}}
}

// AddInbox stores a pending item at the next inbox sequence number of its
// session. An empty delivery means steer, an empty kind means prompt, and an
// empty id gets a new one. It publishes inbox.added.
func (s *Store) AddInbox(ctx context.Context, it InboxItem) (InboxItem, error) {
	if it.SessionID == "" {
		return InboxItem{}, fmt.Errorf("%w: session id is required", ErrInvalid)
	}
	if it.Kind == "" {
		it.Kind = InboxPrompt
	}
	if it.Kind != InboxPrompt && it.Kind != InboxCompact {
		return InboxItem{}, fmt.Errorf("%w: unknown inbox kind %q", ErrInvalid, it.Kind)
	}
	if it.Delivery == "" {
		it.Delivery = DeliverySteer
	}
	if err := checkDelivery(it.Delivery); err != nil {
		return InboxItem{}, err
	}
	now := s.now()
	if it.ID == "" {
		it.ID = newID(PrefixInbox, now)
	}
	it.Status, it.MessageID = InboxPending, ""
	it.TimeCreated, it.TimeUpdated = now.UnixMilli(), now.UnixMilli()
	var refsArg any
	if len(it.Refs) > 0 {
		if !json.Valid(it.Refs) {
			return InboxItem{}, fmt.Errorf("%w: refs is not valid JSON", ErrInvalid)
		}
		refsArg = string(it.Refs)
	}
	noticeArg, err := jsonArg(it.Notice)
	if err != nil {
		return InboxItem{}, err
	}
	err = s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		if err := mustExist(ctx, tx, `SELECT 1 FROM session WHERE id = ?`, it.SessionID); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq), 0) + 1 FROM session_inbox WHERE session_id = ?`,
			it.SessionID).Scan(&it.Seq); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO session_inbox (`+inboxCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			it.ID, it.SessionID, it.Seq, it.Kind, it.Delivery, nullStr(it.Text), nullStr(it.Agent), it.Status, nil,
			it.TimeCreated, it.TimeUpdated, it.Synthetic, refsArg, nullStr(it.ReasoningEffort), noticeArg); err != nil {
			return err
		}
		*ev = append(*ev, inboxEvent(event.TypeInboxAdded, it))
		return nil
	})
	if err != nil {
		return InboxItem{}, err
	}
	return it, nil
}

func checkDelivery(d string) error {
	if d != DeliverySteer && d != DeliveryQueue {
		return fmt.Errorf("%w: unknown delivery %q", ErrInvalid, d)
	}
	return nil
}

// PendingInbox returns the pending items of a session in sequence order: an
// empty (non-nil) slice when there are none, ErrNotFound for an unknown
// session.
func (s *Store) PendingInbox(ctx context.Context, sessionID string) ([]InboxItem, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, wrapStorage(err)
	}
	defer tx.Rollback()
	if err := mustExist(ctx, tx, `SELECT 1 FROM session WHERE id = ?`, sessionID); err != nil {
		return nil, wrapStorage(err)
	}
	rows, err := tx.QueryContext(ctx, `SELECT `+inboxCols+` FROM session_inbox
		WHERE session_id = ? AND status = ? ORDER BY seq`, sessionID, InboxPending)
	if err != nil {
		return nil, wrapStorage(err)
	}
	defer rows.Close()
	out := []InboxItem{}
	for rows.Next() {
		it, err := scanInbox(rows)
		if err != nil {
			return nil, wrapStorage(err)
		}
		out = append(out, it)
	}
	return out, wrapStorage(rows.Err())
}

// pendingItem loads an item for a change and fails with ErrNotPending when it
// was already delivered or cancelled.
func pendingItem(ctx context.Context, tx *sql.Tx, id string) (InboxItem, error) {
	it, err := getInbox(ctx, tx, id)
	if err != nil {
		return InboxItem{}, err
	}
	if it.Status != InboxPending {
		return InboxItem{}, ErrNotPending
	}
	return it, nil
}

// SetDelivery switches a pending item between steer and queue and publishes
// inbox.changed. Setting the delivery it already has changes nothing and
// publishes nothing.
func (s *Store) SetDelivery(ctx context.Context, id, delivery string) (InboxItem, error) {
	if err := checkDelivery(delivery); err != nil {
		return InboxItem{}, err
	}
	var out InboxItem
	err := s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		it, err := pendingItem(ctx, tx, id)
		if err != nil {
			return err
		}
		if it.Delivery == delivery {
			out = it
			return nil
		}
		it.Delivery, it.TimeUpdated = delivery, s.ms()
		if _, err := tx.ExecContext(ctx, `UPDATE session_inbox SET delivery = ?, time_updated = ? WHERE id = ?`,
			it.Delivery, it.TimeUpdated, id); err != nil {
			return err
		}
		out = it
		*ev = append(*ev, inboxEvent(event.TypeInboxChanged, it))
		return nil
	})
	if err != nil {
		return InboxItem{}, err
	}
	return out, nil
}

// UpdateInboxText replaces the text of a pending item and publishes
// inbox.changed. Text that is empty after trimming fails with ErrInvalid; an
// item that is no longer pending fails with ErrNotPending.
func (s *Store) UpdateInboxText(ctx context.Context, id, text string) (InboxItem, error) {
	if strings.TrimSpace(text) == "" {
		return InboxItem{}, fmt.Errorf("%w: text is required", ErrInvalid)
	}
	var out InboxItem
	err := s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		it, err := pendingItem(ctx, tx, id)
		if err != nil {
			return err
		}
		it.Text, it.TimeUpdated = text, s.ms()
		if _, err := tx.ExecContext(ctx, `UPDATE session_inbox SET text = ?, time_updated = ? WHERE id = ?`,
			it.Text, it.TimeUpdated, id); err != nil {
			return err
		}
		out = it
		*ev = append(*ev, inboxEvent(event.TypeInboxChanged, it))
		return nil
	})
	if err != nil {
		return InboxItem{}, err
	}
	return out, nil
}

// MoveInbox swaps the sequence number of a pending item with the neighbouring
// pending item of the session in direction dir ("up" is earlier, "down" is
// later), in one transaction, and publishes inbox.changed for both. At either
// end it changes nothing. The item must belong to sessionID (else
// ErrNotFound) and be pending (else ErrNotPending).
func (s *Store) MoveInbox(ctx context.Context, sessionID, id, dir string) (InboxItem, error) {
	if dir != "up" && dir != "down" {
		return InboxItem{}, fmt.Errorf("%w: unknown move %q", ErrInvalid, dir)
	}
	var out InboxItem
	err := s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		it, err := pendingItem(ctx, tx, id)
		if err != nil {
			return err
		}
		if it.SessionID != sessionID {
			return ErrNotFound
		}
		out = it
		cmp, order := "<", "DESC"
		if dir == "down" {
			cmp, order = ">", "ASC"
		}
		other, err := scanInbox(tx.QueryRowContext(ctx, `SELECT `+inboxCols+` FROM session_inbox
			WHERE session_id = ? AND status = ? AND seq `+cmp+` ? ORDER BY seq `+order+` LIMIT 1`,
			sessionID, InboxPending, it.Seq))
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		// (session_id, seq) is unique, so park the item on a free negative seq.
		now := s.ms()
		for _, q := range []struct {
			seq int64
			id  string
		}{{-1, it.ID}, {it.Seq, other.ID}, {other.Seq, it.ID}} {
			if _, err := tx.ExecContext(ctx, `UPDATE session_inbox SET seq = ?, time_updated = ? WHERE id = ?`,
				q.seq, now, q.id); err != nil {
				return err
			}
		}
		it.Seq, other.Seq = other.Seq, it.Seq
		it.TimeUpdated, other.TimeUpdated = now, now
		out = it
		*ev = append(*ev, inboxEvent(event.TypeInboxChanged, it), inboxEvent(event.TypeInboxChanged, other))
		return nil
	})
	if err != nil {
		return InboxItem{}, err
	}
	return out, nil
}

// CancelInbox marks a pending item cancelled so it is never delivered, and
// publishes inbox.removed.
func (s *Store) CancelInbox(ctx context.Context, id string) (InboxItem, error) {
	var out InboxItem
	err := s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		it, err := pendingItem(ctx, tx, id)
		if err != nil {
			return err
		}
		it.Status, it.TimeUpdated = InboxCancelled, s.ms()
		if _, err := tx.ExecContext(ctx, `UPDATE session_inbox SET status = ?, time_updated = ? WHERE id = ?`,
			it.Status, it.TimeUpdated, id); err != nil {
			return err
		}
		out = it
		*ev = append(*ev, inboxEvent(event.TypeInboxRemoved, it))
		return nil
	})
	if err != nil {
		return InboxItem{}, err
	}
	return out, nil
}

// DeliverInbox appends user (a user message of the item's session) with its
// text part and marks the item delivered, in one transaction, so an item
// becomes at most one message. A text part with an empty id is not stored
// (a compaction request has no text). It publishes message.updated,
// message.part.updated and inbox.delivered; an item that is no longer
// pending fails with ErrNotPending and stores nothing.
//
// extra are further parts of the message (attachments), stored after the text
// part in the given order.
func (s *Store) DeliverInbox(ctx context.Context, id string, user Message, text Part, extra ...Part) error {
	if err := checkDeliverInput(user, &text); err != nil {
		return err
	}
	return s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		return s.deliverTx(ctx, tx, ev, id, user, text, extra)
	})
}

// checkDeliverInput checks the message and text part of a delivery and
// defaults the part type to text.
func checkDeliverInput(user Message, text *Part) error {
	if user.ID == "" {
		return fmt.Errorf("%w: message id is required", ErrInvalid)
	}
	if user.Role != RoleUser {
		return fmt.Errorf("%w: an inbox item becomes a user message, not %q", ErrInvalid, user.Role)
	}
	if text.ID != "" {
		if text.Type == "" {
			text.Type = PartText
		}
		if !json.Valid(text.Data) {
			return fmt.Errorf("%w: part data is not valid JSON", ErrInvalid)
		}
	}
	return nil
}

// deliverTx is the body of DeliverInbox inside tx.
func (s *Store) deliverTx(ctx context.Context, tx *sql.Tx, ev *[]pending, id string, user Message, text Part, extra []Part) error {
	it, err := pendingItem(ctx, tx, id)
	if err != nil {
		return err
	}
	if user.SessionID == "" {
		user.SessionID = it.SessionID
	}
	if user.SessionID != it.SessionID {
		return fmt.Errorf("%w: message session differs from the item's session", ErrInvalid)
	}
	now := s.ms()
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq), 0) + 1 FROM message WHERE session_id = ?`,
		user.SessionID).Scan(&user.Seq); err != nil {
		return err
	}
	if user.TimeCreated == 0 {
		user.TimeCreated = now
	}
	if err := insertMessage(ctx, tx, user); err != nil {
		return err
	}
	*ev = append(*ev, pending{event.TypeMessageUpdated, map[string]any{"message": user}})
	if text.ID != "" {
		text.MessageID, text.SessionID, text.Ordinal = user.ID, user.SessionID, 0
		if text.TimeCreated == 0 {
			text.TimeCreated = now
		}
		if text.TimeUpdated == 0 {
			text.TimeUpdated = now
		}
		if err := insertPart(ctx, tx, text); err != nil {
			return err
		}
		*ev = append(*ev, pending{event.TypeMessagePartUpdate, map[string]any{"part": text}})
	}
	for i, p := range extra {
		p.MessageID, p.SessionID, p.Ordinal = user.ID, user.SessionID, int64(i+1)
		if p.Type == "" {
			p.Type = PartText
		}
		if p.TimeCreated == 0 {
			p.TimeCreated = now
		}
		if p.TimeUpdated == 0 {
			p.TimeUpdated = now
		}
		if err := insertPart(ctx, tx, p); err != nil {
			return err
		}
		*ev = append(*ev, pending{event.TypeMessagePartUpdate, map[string]any{"part": p}})
	}
	it.Status, it.MessageID, it.TimeUpdated = InboxDelivered, user.ID, now
	if _, err := tx.ExecContext(ctx, `UPDATE session_inbox SET status = ?, message_id = ?, time_updated = ? WHERE id = ?`,
		it.Status, it.MessageID, it.TimeUpdated, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE session SET time_updated = ? WHERE id = ?`, now, user.SessionID); err != nil {
		return err
	}
	*ev = append(*ev, inboxEvent(event.TypeInboxDelivered, it))
	return nil
}
