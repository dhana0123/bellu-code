package session

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/event"
)

// PrefixSchedule is the id prefix of schedules.
const PrefixSchedule = "sch_"

// NewScheduleID returns a new sortable random schedule id.
func NewScheduleID() string { return newID(PrefixSchedule, time.Now()) }

// Schedule statuses.
const (
	ScheduleActive = "active"
	SchedulePaused = "paused"
	ScheduleDone   = "done"
)

// Schedule run outcomes.
const (
	ScheduleFired   = "fired"   // the prompt was sent on time
	ScheduleLate    = "late"    // the prompt was sent after its time (the server was down)
	ScheduleSkipped = "skipped" // slots passed while the server was down were dropped
	ScheduleFailed  = "failed"  // the prompt could not be sent, or the check failed
	ScheduleChecked = "checked" // the condition did not pass; nothing was sent
	ScheduleExpired = "expired" // an until schedule ended before its condition passed
)

// ScheduleCondition is a check run before a schedule fires, with no model
// call: a shell command (Run) or a codemode program (Code).
type ScheduleCondition struct {
	Run     string `json:"run,omitempty" jsonschema:"Shell command run in the session folder. Alone, exit 0 passes; its output is added to the prompt"`
	Is      string `json:"is,omitempty" jsonschema:"With run: pass when the exit is 0 and the trimmed output equals this"`
	Matches string `json:"matches,omitempty" jsonschema:"With run: pass when the exit is 0 and the output matches this regular expression"`
	Changes bool   `json:"changes,omitempty" jsonschema:"With run: pass when the exit is 0 and the output differs from the last check"`
	Code    string `json:"code,omitempty" jsonschema:"Codemode program with globals state, now and runs; returns a boolean or {wake, state, message}"`
}

// ScheduleWhen says when a schedule fires: exactly one of In, At, Every
// and Cron is set.
type ScheduleWhen struct {
	In    string `json:"in,omitempty" jsonschema:"Fire once after this delay, like \"20 minutes\""`
	At    string `json:"at,omitempty" jsonschema:"Fire once at this time: RFC 3339, or a wall-clock time like 2026-10-27T09:00 in tz"`
	Every string `json:"every,omitempty" jsonschema:"Fire every interval, like \"1 hour\"; at least 30 seconds"`
	Cron  string `json:"cron,omitempty" jsonschema:"Fire on a five-field cron expression, like \"0 9 * * 1-5\""`
	TZ    string `json:"tz,omitempty" jsonschema:"IANA time zone of at and cron; empty is the server's zone"`
}

// ScheduleEnds stops a repeating schedule at the first limit reached.
type ScheduleEnds struct {
	After string `json:"after,omitempty" jsonschema:"Stop after this long, like \"8 hours\""`
	At    string `json:"at,omitempty" jsonschema:"Stop at this time"`
	Times int    `json:"times,omitempty" jsonschema:"Stop after this many runs"`
}

// Schedule is a prompt sent to a session later.
type Schedule struct {
	ID        string        `json:"id"`
	SessionID string        `json:"session_id"`
	Name      string        `json:"name,omitempty"`
	When      ScheduleWhen  `json:"when"`
	Ends      *ScheduleEnds `json:"ends,omitempty"`
	// If is checked on every slot; the prompt is sent when it passes.
	If *ScheduleCondition `json:"if,omitempty"`
	// Until is polled; the prompt is sent once when it passes, then the
	// schedule is done.
	Until       *ScheduleCondition `json:"until,omitempty"`
	Prompt      string             `json:"prompt"`
	Status      string             `json:"status" jsonschema:"active, paused or done"`
	NextDue     *int64             `json:"next_due,omitempty" jsonschema:"Unix milliseconds of the next run"`
	EndsAt      *int64             `json:"ends_at,omitempty"`
	Remaining   *int               `json:"remaining,omitempty" jsonschema:"Runs left when ends.times is set"`
	RunCount    int                `json:"run_count"`
	LastFired   *int64             `json:"last_fired,omitempty"`
	LastOutcome string             `json:"last_outcome,omitempty" jsonschema:"fired, late, skipped or failed"`
	LastError   string             `json:"last_error,omitempty"`
	// CheckState is the state a code check returned, or the last output of
	// a shell check.
	CheckState json.RawMessage `json:"check_state,omitempty"`
	CheckCount int             `json:"check_count"`
	LastOutput string          `json:"last_output,omitempty" jsonschema:"Output of the last check"`
	// Approved lists the tool permission keys a code check may call
	// unattended, approved when the schedule was made.
	Approved    []string `json:"approved,omitempty"`
	TimeCreated int64    `json:"time_created"`
	TimeUpdated int64    `json:"time_updated"`
}

const scheduleCols = `id, session_id, name, when_json, ends_json, prompt, status, next_due, ends_at, remaining,
	run_count, last_fired, last_outcome, last_error, time_created, time_updated,
	if_json, until_json, check_state, check_count, last_output, approved_json`

func scanSchedule(r scanner) (Schedule, error) {
	var (
		s                   Schedule
		when                string
		ends                sql.NullString
		next, endsAt, fired sql.NullInt64
		remaining           sql.NullInt64
		ifj, untilj, state  sql.NullString
		approved            sql.NullString
	)
	if err := r.Scan(&s.ID, &s.SessionID, &s.Name, &when, &ends, &s.Prompt, &s.Status, &next, &endsAt, &remaining,
		&s.RunCount, &fired, &s.LastOutcome, &s.LastError, &s.TimeCreated, &s.TimeUpdated,
		&ifj, &untilj, &state, &s.CheckCount, &s.LastOutput, &approved); err != nil {
		return s, err
	}
	for _, c := range []struct {
		raw sql.NullString
		dst **ScheduleCondition
	}{{ifj, &s.If}, {untilj, &s.Until}} {
		if c.raw.Valid && c.raw.String != "" {
			*c.dst = &ScheduleCondition{}
			if err := json.Unmarshal([]byte(c.raw.String), *c.dst); err != nil {
				return s, err
			}
		}
	}
	if state.Valid && state.String != "" {
		s.CheckState = json.RawMessage(state.String)
	}
	if approved.Valid && approved.String != "" {
		if err := json.Unmarshal([]byte(approved.String), &s.Approved); err != nil {
			return s, err
		}
	}
	if err := json.Unmarshal([]byte(when), &s.When); err != nil {
		return s, err
	}
	if ends.Valid && ends.String != "" {
		s.Ends = &ScheduleEnds{}
		if err := json.Unmarshal([]byte(ends.String), s.Ends); err != nil {
			return s, err
		}
	}
	if next.Valid {
		s.NextDue = &next.Int64
	}
	if endsAt.Valid {
		s.EndsAt = &endsAt.Int64
	}
	if fired.Valid {
		s.LastFired = &fired.Int64
	}
	if remaining.Valid {
		n := int(remaining.Int64)
		s.Remaining = &n
	}
	return s, nil
}

func nullInt(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func scheduleArgs(s Schedule) ([]any, error) {
	when, err := json.Marshal(s.When)
	if err != nil {
		return nil, err
	}
	var ends any
	if s.Ends != nil {
		b, err := json.Marshal(s.Ends)
		if err != nil {
			return nil, err
		}
		ends = string(b)
	}
	var remaining any
	if s.Remaining != nil {
		remaining = *s.Remaining
	}
	cond := func(c *ScheduleCondition) any {
		if c == nil {
			return nil
		}
		b, _ := json.Marshal(c)
		return string(b)
	}
	var approved any
	if len(s.Approved) > 0 {
		b, _ := json.Marshal(s.Approved)
		approved = string(b)
	}
	return []any{s.ID, s.SessionID, s.Name, string(when), ends, s.Prompt, s.Status, nullInt(s.NextDue), nullInt(s.EndsAt),
		remaining, s.RunCount, nullInt(s.LastFired), s.LastOutcome, s.LastError, s.TimeCreated, s.TimeUpdated,
		cond(s.If), cond(s.Until), rawOrNil(s.CheckState), s.CheckCount, s.LastOutput, approved}, nil
}

func rawOrNil(b json.RawMessage) any {
	if len(b) == 0 {
		return nil
	}
	return string(b)
}

// CreateSchedule stores a new schedule of an existing session. The caller
// computes its timing (see the schedule package); an empty ID gets a new one.
// It publishes schedule.updated.
func (s *Store) CreateSchedule(ctx context.Context, sc Schedule) (Schedule, error) {
	if sc.ID == "" {
		sc.ID = NewScheduleID()
	}
	if sc.Status == "" {
		sc.Status = ScheduleActive
	}
	err := s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		if err := mustExist(ctx, tx, `SELECT 1 FROM session WHERE id = ?`, sc.SessionID); err != nil {
			return err
		}
		now := s.ms()
		sc.TimeCreated, sc.TimeUpdated = now, now
		args, err := scheduleArgs(sc)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schedule (`+scheduleCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, args...); err != nil {
			return err
		}
		*ev = append(*ev, pending{event.TypeScheduleUpdated, map[string]any{"schedule": sc}})
		return nil
	})
	return sc, err
}

// GetSchedule returns one schedule or ErrNotFound.
func (s *Store) GetSchedule(ctx context.Context, id string) (Schedule, error) {
	sc, err := scanSchedule(s.db.QueryRowContext(ctx, `SELECT `+scheduleCols+` FROM schedule WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Schedule{}, ErrNotFound
	}
	return sc, wrapStorage(err)
}

func (s *Store) querySchedules(ctx context.Context, where string, args ...any) ([]Schedule, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+scheduleCols+` FROM schedule `+where, args...)
	if err != nil {
		return nil, wrapStorage(err)
	}
	defer rows.Close()
	out := []Schedule{}
	for rows.Next() {
		sc, err := scanSchedule(rows)
		if err != nil {
			return nil, wrapStorage(err)
		}
		out = append(out, sc)
	}
	return out, wrapStorage(rows.Err())
}

// ListSchedules returns the schedules of a session, oldest first.
func (s *Store) ListSchedules(ctx context.Context, sessionID string) ([]Schedule, error) {
	return s.querySchedules(ctx, `WHERE session_id = ? ORDER BY time_created, id`, sessionID)
}

// DueSchedules returns the active schedules due at or before now (unix
// milliseconds), earliest first.
func (s *Store) DueSchedules(ctx context.Context, now int64) ([]Schedule, error) {
	return s.querySchedules(ctx, `WHERE status = 'active' AND next_due IS NOT NULL AND next_due <= ? ORDER BY next_due, id`, now)
}

// NextScheduleDue returns the earliest next run of an active schedule, or
// false when none is planned.
func (s *Store) NextScheduleDue(ctx context.Context) (int64, bool, error) {
	var v sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT MIN(next_due) FROM schedule WHERE status = 'active'`).Scan(&v)
	return v.Int64, v.Valid, wrapStorage(err)
}

// SaveSchedule writes the mutable fields of sc (status, timing, run record)
// and publishes schedule.updated. It returns ErrNotFound when the schedule
// is gone.
func (s *Store) SaveSchedule(ctx context.Context, sc Schedule) (Schedule, error) {
	err := s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		sc.TimeUpdated = s.ms()
		var remaining any
		if sc.Remaining != nil {
			remaining = *sc.Remaining
		}
		res, err := tx.ExecContext(ctx, `UPDATE schedule SET status = ?, next_due = ?, ends_at = ?, remaining = ?, run_count = ?,
			last_fired = ?, last_outcome = ?, last_error = ?, time_updated = ?, check_state = ?, check_count = ?, last_output = ?
			WHERE id = ?`,
			sc.Status, nullInt(sc.NextDue), nullInt(sc.EndsAt), remaining, sc.RunCount, nullInt(sc.LastFired),
			sc.LastOutcome, sc.LastError, sc.TimeUpdated, rawOrNil(sc.CheckState), sc.CheckCount, sc.LastOutput, sc.ID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		*ev = append(*ev, pending{event.TypeScheduleUpdated, map[string]any{"schedule": sc}})
		return nil
	})
	return sc, err
}

// DeleteSchedule removes a schedule and publishes schedule.deleted.
func (s *Store) DeleteSchedule(ctx context.Context, id string) error {
	return s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		var sid string
		if err := tx.QueryRowContext(ctx, `SELECT session_id FROM schedule WHERE id = ?`, id).Scan(&sid); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM schedule WHERE id = ?`, id); err != nil {
			return err
		}
		*ev = append(*ev, pending{event.TypeScheduleDeleted, map[string]any{"schedule_id": id, "session_id": sid}})
		return nil
	})
}
