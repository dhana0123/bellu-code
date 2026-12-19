package session

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Claim marks a session whose turn is in flight. It is written in the
// transaction that starts the turn, renewed by the owning process while the
// turn runs and removed when the turn ends with a terminal outcome. A
// graceful shutdown keeps it, so the next start resumes the turn.
type Claim struct {
	SessionID string `json:"session_id"`
	// Instance is the random id of the owning process.
	Instance string `json:"instance"`
	// Heartbeat is the last renewal, in unix milliseconds.
	Heartbeat int64 `json:"heartbeat"`
	// Resumes counts the restarts of the current turn; a terminal outcome
	// removes the claim and so resets it.
	Resumes int `json:"resumes"`
}

// Claim timings and the resume budget.
const (
	// ClaimBeat is how often the owner renews the heartbeat.
	ClaimBeat = 10 * time.Second
	// ClaimStale is how long a heartbeat may be missing before the claim
	// counts as orphaned.
	ClaimStale = 30 * time.Second
	// MaxResumes is how often one turn is resumed after a restart before it
	// is failed instead.
	MaxResumes = 10
)

// ErrClaimed means another live process holds a fresh claim on the session.
var ErrClaimed = errors.New("session: the session's turn runs in another process")

// fresh reports whether c was renewed within ClaimStale of now (unix ms).
func (c Claim) fresh(now int64) bool { return now-c.Heartbeat < ClaimStale.Milliseconds() }

const claimCols = `session_id, instance, heartbeat, resumes`

func scanClaim(r scanner) (Claim, error) {
	var c Claim
	err := r.Scan(&c.SessionID, &c.Instance, &c.Heartbeat, &c.Resumes)
	return c, err
}

func getClaim(ctx context.Context, q querier, sessionID string) (Claim, bool, error) {
	c, err := scanClaim(q.QueryRowContext(ctx, `SELECT `+claimCols+` FROM session_claim WHERE session_id = ?`, sessionID))
	if errors.Is(err, sql.ErrNoRows) {
		return Claim{}, false, nil
	}
	if err != nil {
		return Claim{}, false, err
	}
	return c, true, nil
}

// claimTx writes c with the heartbeat now. It fails with ErrClaimed when a
// fresh claim of another instance exists; a stale one is taken over.
func claimTx(ctx context.Context, tx *sql.Tx, c Claim, now int64) error {
	if c.Instance == "" {
		return fmt.Errorf("%w: claim instance is required", ErrInvalid)
	}
	old, ok, err := getClaim(ctx, tx, c.SessionID)
	if err != nil {
		return err
	}
	if ok && old.Instance != c.Instance && old.fresh(now) {
		return ErrClaimed
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO session_claim (`+claimCols+`) VALUES (?,?,?,?)
		ON CONFLICT(session_id) DO UPDATE SET instance = excluded.instance, heartbeat = excluded.heartbeat,
		resumes = excluded.resumes`, c.SessionID, c.Instance, now, c.Resumes)
	return err
}

// ClaimSession claims a session for c.Instance with c.Resumes and the
// current time as heartbeat. It fails with ErrClaimed when a fresh claim of
// another instance exists and with ErrNotFound for an unknown session.
func (s *Store) ClaimSession(ctx context.Context, c Claim) error {
	return s.write(ctx, func(tx *sql.Tx, _ *[]pending) error {
		if err := mustExist(ctx, tx, `SELECT 1 FROM session WHERE id = ?`, c.SessionID); err != nil {
			return err
		}
		return claimTx(ctx, tx, c, s.ms())
	})
}

// BeatClaim renews the heartbeat of the claim instance holds. It returns
// ErrNotFound when the claim is gone or held by another instance.
func (s *Store) BeatClaim(ctx context.Context, sessionID, instance string) error {
	return s.write(ctx, func(tx *sql.Tx, _ *[]pending) error {
		res, err := tx.ExecContext(ctx, `UPDATE session_claim SET heartbeat = ? WHERE session_id = ? AND instance = ?`,
			s.ms(), sessionID, instance)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// ReleaseClaim removes the claim instance holds; it is called with the
// terminal outcome of a turn (completed, failed, user abort). A claim held
// by another instance, or none, is left as it is.
func (s *Store) ReleaseClaim(ctx context.Context, sessionID, instance string) error {
	return s.write(ctx, func(tx *sql.Tx, _ *[]pending) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM session_claim WHERE session_id = ? AND instance = ?`, sessionID, instance)
		return err
	})
}

// GetClaim returns the claim of a session and whether there is one.
func (s *Store) GetClaim(ctx context.Context, sessionID string) (Claim, bool, error) {
	c, ok, err := getClaim(ctx, s.db, sessionID)
	return c, ok, wrapStorage(err)
}

// ClaimedElsewhere reports whether an instance other than instance holds a
// fresh claim on the session. An empty instance counts every fresh claim.
func (s *Store) ClaimedElsewhere(ctx context.Context, sessionID, instance string) (bool, error) {
	c, ok, err := s.GetClaim(ctx, sessionID)
	if err != nil || !ok {
		return false, err
	}
	return c.Instance != instance && c.fresh(s.ms()), nil
}

// Orphans lists the claims whose heartbeat is ClaimStale or more older than
// now, in session id order.
func (s *Store) Orphans(ctx context.Context, now time.Time) ([]Claim, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+claimCols+` FROM session_claim WHERE heartbeat <= ? ORDER BY session_id`,
		now.UnixMilli()-ClaimStale.Milliseconds())
	if err != nil {
		return nil, wrapStorage(err)
	}
	defer rows.Close()
	out := []Claim{}
	for rows.Next() {
		c, err := scanClaim(rows)
		if err != nil {
			return nil, wrapStorage(err)
		}
		out = append(out, c)
	}
	return out, wrapStorage(rows.Err())
}

// TurnStart is the input of BeginTurn.
type TurnStart struct {
	// Claim is written for the session when Claim.Instance is set.
	Claim Claim
	// ItemID, when set, names the pending inbox item delivered as the first
	// user message of the turn: User with its text part Text (see
	// DeliverInbox).
	ItemID string
	User   Message
	Text   Part
	// Extra are further parts of the user message, stored after Text.
	Extra []Part
}

// BeginTurn is the transaction that starts a turn of a session: it takes
// the claim, settles what an interrupted earlier turn left open (see
// SettleStale) and delivers the first inbox item. A fresh claim of another
// instance fails with ErrClaimed and changes nothing; an item that is no
// longer pending fails with ErrNotPending and changes nothing.
func (s *Store) BeginTurn(ctx context.Context, sessionID string, ts TurnStart) (Settled, error) {
	if ts.ItemID != "" {
		if err := checkDeliverInput(ts.User, &ts.Text); err != nil {
			return Settled{}, err
		}
	}
	var out Settled
	err := s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		if err := mustExist(ctx, tx, `SELECT 1 FROM session WHERE id = ?`, sessionID); err != nil {
			return err
		}
		now := s.ms()
		if ts.Claim.Instance != "" {
			c := ts.Claim
			c.SessionID = sessionID
			if err := claimTx(ctx, tx, c, now); err != nil {
				return err
			}
		}
		var err error
		if out, err = settleTx(ctx, tx, sessionID, now, ev); err != nil {
			return err
		}
		if ts.ItemID != "" {
			if ts.User.SessionID == "" {
				ts.User.SessionID = sessionID
			}
			return s.deliverTx(ctx, tx, ev, ts.ItemID, ts.User, ts.Text, ts.Extra)
		}
		return nil
	})
	if err != nil {
		return Settled{}, err
	}
	return out, nil
}
