package session

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/dhana0123/bellu-code/internal/core/event"
)

// InstructionValue is one instruction entry with its content.
type InstructionValue struct {
	Key   string
	Value string
}

// InstructionHash is one instruction entry by the hash of its content.
type InstructionHash struct {
	Key  string `json:"key"`
	Hash string `json:"hash"`
}

// InstructionState is the stored instruction state of a session. Initial
// lists the entries of the Instruction_Baseline, Current the entries the
// model was last told about; both keep render order.
type InstructionState struct {
	Initial []InstructionHash
	Current []InstructionHash
}

// HashInstruction returns the hex sha256 of an entry value.
func HashInstruction(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// HashInstructions returns the hashes of values, in order.
func HashInstructions(values []InstructionValue) []InstructionHash {
	out := make([]InstructionHash, 0, len(values))
	for _, v := range values {
		out = append(out, InstructionHash{Key: v.Key, Hash: HashInstruction(v.Value)})
	}
	return out
}

// InstructionUpdate is a synthetic user message that tells the model about
// changed instruction entries.
type InstructionUpdate struct {
	MessageID string
	SessionID string
	TurnID    string
	Agent     string
	Text      string             // the message text
	Current   []InstructionValue // all entries of the step, in render order
}

// GetInstructionState returns the instruction state of a session; ok is
// false when the session has none yet.
func (s *Store) GetInstructionState(ctx context.Context, sessionID string) (st InstructionState, ok bool, err error) {
	var initial, current string
	err = s.db.QueryRowContext(ctx, `SELECT initial, current FROM session_instruction WHERE session_id = ?`, sessionID).
		Scan(&initial, &current)
	if errors.Is(err, sql.ErrNoRows) {
		return InstructionState{}, false, nil
	}
	if err != nil {
		return InstructionState{}, false, wrapStorage(err)
	}
	if st.Initial, err = decodeHashes(initial); err != nil {
		return InstructionState{}, false, wrapStorage(err)
	}
	if st.Current, err = decodeHashes(current); err != nil {
		return InstructionState{}, false, wrapStorage(err)
	}
	return st, true, nil
}

// StartInstructions stores values as the baseline and current state of a
// session. It does nothing when the session already has a state, so the
// first baseline is kept.
func (s *Store) StartInstructions(ctx context.Context, sessionID string, values []InstructionValue) error {
	return s.write(ctx, func(tx *sql.Tx, _ *[]pending) error {
		if err := mustExist(ctx, tx, `SELECT 1 FROM session WHERE id = ?`, sessionID); err != nil {
			return err
		}
		for _, v := range values {
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO instruction_blob (hash, value) VALUES (?, ?)`,
				HashInstruction(v.Value), v.Value); err != nil {
				return err
			}
		}
		enc, err := encodeHashes(HashInstructions(values))
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO session_instruction (session_id, initial, current) VALUES (?, ?, ?)`,
			sessionID, enc, enc)
		return err
	})
}

// InstructionBaseline returns the baseline entries of a session with their
// stored values, in render order. It returns ErrNotFound when the session
// has no instruction state.
func (s *Store) InstructionBaseline(ctx context.Context, sessionID string) ([]InstructionValue, error) {
	st, ok, err := s.GetInstructionState(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNotFound
	}
	out := make([]InstructionValue, 0, len(st.Initial))
	for _, h := range st.Initial {
		var v string
		if err := s.db.QueryRowContext(ctx, `SELECT value FROM instruction_blob WHERE hash = ?`, h.Hash).Scan(&v); err != nil {
			return nil, wrapStorage(fmt.Errorf("instruction value %s: %w", h.Hash, err))
		}
		out = append(out, InstructionValue{Key: h.Key, Value: v})
	}
	return out, nil
}

// AddInstructionUpdate stores u as a synthetic user message with one text
// part and sets the session's current state to u.Current, in one
// transaction. The session must have an instruction state.
func (s *Store) AddInstructionUpdate(ctx context.Context, u InstructionUpdate) error {
	m := Message{ID: u.MessageID, SessionID: u.SessionID, Role: RoleUser, TurnID: u.TurnID, Agent: u.Agent, Synthetic: true}
	if err := validateMessage(m); err != nil {
		return err
	}
	data, err := json.Marshal(map[string]any{"text": u.Text})
	if err != nil {
		return err
	}
	enc, err := encodeHashes(HashInstructions(u.Current))
	if err != nil {
		return err
	}
	return s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		if err := mustExist(ctx, tx, `SELECT 1 FROM session_instruction WHERE session_id = ?`, u.SessionID); err != nil {
			return err
		}
		if err := s.appendMessage(ctx, tx, &m, ev); err != nil {
			return err
		}
		now := s.ms()
		p := Part{ID: NewPartID(), MessageID: m.ID, SessionID: m.SessionID, Type: PartText, Data: data,
			TimeCreated: now, TimeUpdated: now}
		if err := insertPart(ctx, tx, p); err != nil {
			return err
		}
		*ev = append(*ev, pending{event.TypeMessagePartUpdate, map[string]any{"part": p}})
		if _, err := tx.ExecContext(ctx, `INSERT INTO instruction_update (message_id, session_id, current) VALUES (?, ?, ?)`,
			m.ID, m.SessionID, enc); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE session_instruction SET current = ? WHERE session_id = ?`, enc, u.SessionID)
		return err
	})
}

// resetInstructions sets the current state of a session to that of its
// newest surviving update message, or to the baseline when none survives.
// CommitRevert calls it after deleting messages.
func resetInstructions(ctx context.Context, tx *sql.Tx, sessionID string) error {
	_, err := tx.ExecContext(ctx, `UPDATE session_instruction SET current = COALESCE(
			(SELECT u.current FROM instruction_update u JOIN message m ON m.id = u.message_id
			 WHERE u.session_id = ? ORDER BY m.seq DESC LIMIT 1),
			initial)
		WHERE session_id = ?`, sessionID, sessionID)
	return err
}

func encodeHashes(h []InstructionHash) (string, error) {
	if h == nil {
		h = []InstructionHash{}
	}
	b, err := json.Marshal(h)
	return string(b), err
}

func decodeHashes(s string) ([]InstructionHash, error) {
	var out []InstructionHash
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		return nil, fmt.Errorf("decode instruction state: %w", err)
	}
	return out, nil
}
