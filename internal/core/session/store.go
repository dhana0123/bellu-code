package session

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/dhana0123/bellu-code/internal/core/event"
)

// ErrStorage wraps any database failure. The operation is rolled back and no
// event is published.
var ErrStorage = errors.New("session: storage failure")

// Store reads and writes sessions, messages and parts. Each method is one
// transaction. Events are published to the bus only after COMMIT; a rolled
// back call publishes nothing.
//
// Events published (payloads are JSON objects):
//
//	CreateSession, ForkSession  session.created          {"session": Session}
//	RenameSession, RevertSession session.updated         {"session": Session}
//	DeleteSession               session.deleted          {"session_id": id} (descendants first)
//	AppendMessage               message.updated          {"message": Message}
//	UpsertPart                  message.part.updated     {"part": Part}
type Store struct {
	db  *sql.DB
	bus *event.Bus // may be nil
	now func() time.Time

	// mu serialises write transactions so SQLite never has to upgrade a read
	// transaction (which fails with SQLITE_BUSY) and so events are published
	// in commit order.
	mu sync.Mutex
}

// NewStore returns a Store over db. bus may be nil, in which case no events
// are published.
func NewStore(db *sql.DB, bus *event.Bus) *Store {
	return &Store{db: db, bus: bus, now: time.Now}
}

type pending struct {
	typ string
	v   any
}

func (s *Store) write(ctx context.Context, fn func(tx *sql.Tx, out *[]pending) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return wrapStorage(err)
	}
	var out []pending
	if err := fn(tx, &out); err != nil {
		_ = tx.Rollback()
		return wrapStorage(err)
	}
	if err := tx.Commit(); err != nil {
		return wrapStorage(err)
	}
	if s.bus != nil {
		for _, p := range out {
			_, _ = s.bus.PublishJSON(p.typ, p.v)
		}
	}
	return nil
}

func wrapStorage(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrInvalidTitle) || errors.Is(err, ErrInvalid) ||
		errors.Is(err, ErrStorage) || errors.Is(err, ErrConflict) || errors.Is(err, ErrNotPending) || errors.Is(err, ErrClaimed) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return fmt.Errorf("%w: %v", ErrStorage, err)
}

func (s *Store) ms() int64 { return s.now().UnixMilli() }

// ValidateTitle trims title and checks the 1-256 character rule.
func ValidateTitle(title string) (string, error) {
	t := strings.TrimSpace(title)
	if n := utf8.RuneCountInString(t); n < 1 || n > MaxTitleLen {
		return "", ErrInvalidTitle
	}
	return t, nil
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

const sessionCols = `id, project_id, parent_id, forked_from, title, agent, provider_id, model_id, revert,
  tokens_input, tokens_output, tokens_cache_read, tokens_cache_write, cost, time_created, time_updated, title_auto, directory`

type scanner interface{ Scan(dest ...any) error }

func scanSession(r scanner) (Session, error) {
	var (
		s                           Session
		parent, forked, prov, model sql.NullString
		revert, dir                 sql.NullString
	)
	err := r.Scan(&s.ID, &s.ProjectID, &parent, &forked, &s.Title, &s.Agent, &prov, &model, &revert,
		&s.TokensInput, &s.TokensOutput, &s.TokensCacheRead, &s.TokensCacheWrite, &s.Cost, &s.TimeCreated, &s.TimeUpdated, &s.TitleAuto, &dir)
	if err != nil {
		return Session{}, err
	}
	s.Directory = dir.String
	s.ParentID = parent.String
	s.ForkedFrom = forked.String
	if prov.Valid || model.Valid {
		s.Model = &ModelRef{ProviderID: prov.String, ModelID: model.String}
	}
	if revert.Valid && revert.String != "" {
		var rv Revert
		if err := json.Unmarshal([]byte(revert.String), &rv); err != nil {
			return Session{}, fmt.Errorf("decode revert: %w", err)
		}
		s.Revert = &rv
	}
	return s, nil
}

func getSession(ctx context.Context, q querier, id string) (Session, error) {
	s, err := scanSession(q.QueryRowContext(ctx, `SELECT `+sessionCols+` FROM session WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, ErrNotFound
	}
	return s, err
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// CreateSession creates a session in an existing project. The last update
// time equals the creation time.
func (s *Store) CreateSession(ctx context.Context, in CreateSession) (Session, error) {
	now := s.now()
	title := DefaultTitle(now)
	if in.Title != nil {
		t, err := ValidateTitle(*in.Title)
		if err != nil {
			return Session{}, err
		}
		title = t
	}
	if in.ProjectID == "" {
		return Session{}, fmt.Errorf("%w: project id is required", ErrInvalid)
	}
	agent := in.Agent
	if agent == "" {
		agent = DefaultAgent
	}
	var out Session
	err := s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		if err := mustExist(ctx, tx, `SELECT 1 FROM project WHERE id = ?`, in.ProjectID); err != nil {
			return err
		}
		if in.ParentID != "" {
			if err := mustExist(ctx, tx, `SELECT 1 FROM session WHERE id = ?`, in.ParentID); err != nil {
				return err
			}
		}
		var prov, model any
		if in.Model != nil {
			prov, model = nullStr(in.Model.ProviderID), nullStr(in.Model.ModelID)
		}
		id := newID(PrefixSession, now)
		ms := now.UnixMilli()
		// Only a top-level session with the default title gets a generated one.
		auto := in.Title == nil && in.ParentID == ""
		if _, err := tx.ExecContext(ctx, `INSERT INTO session
			(id, project_id, parent_id, title, agent, provider_id, model_id, time_created, time_updated, title_auto, directory)
			VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
			id, in.ProjectID, nullStr(in.ParentID), title, agent, prov, model, ms, ms, auto, nullStr(in.Directory)); err != nil {
			return err
		}
		var err error
		if out, err = getSession(ctx, tx, id); err != nil {
			return err
		}
		*ev = append(*ev, pending{event.TypeSessionCreated, map[string]any{"session": out}})
		return nil
	})
	if err != nil {
		return Session{}, err
	}
	return out, nil
}

func mustExist(ctx context.Context, q querier, query string, args ...any) error {
	var one int
	err := q.QueryRowContext(ctx, query, args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// ListSessions returns the sessions of a project ordered by time_updated
// DESC, id DESC. It returns an empty (non-nil) slice when there are none.
func (s *Store) ListSessions(ctx context.Context, projectID string) ([]Session, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+sessionCols+
		` FROM session WHERE project_id = ? ORDER BY time_updated DESC, id DESC`, projectID)
	if err != nil {
		return nil, wrapStorage(err)
	}
	defer rows.Close()
	out := []Session{}
	for rows.Next() {
		ses, err := scanSession(rows)
		if err != nil {
			return nil, wrapStorage(err)
		}
		out = append(out, ses)
	}
	return out, wrapStorage(rows.Err())
}

// GetSession returns the session or ErrNotFound.
func (s *Store) GetSession(ctx context.Context, id string) (Session, error) {
	ses, err := getSession(ctx, s.db, id)
	if err != nil {
		return Session{}, wrapStorage(err)
	}
	return ses, nil
}

// RenameSession changes only the title (trimmed, 1-256 characters) and the
// update time.
func (s *Store) RenameSession(ctx context.Context, id, title string) (Session, error) {
	t, err := ValidateTitle(title)
	if err != nil {
		return Session{}, err
	}
	var out Session
	err = s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		if err := mustExist(ctx, tx, `SELECT 1 FROM session WHERE id = ?`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE session SET title = ?, title_auto = 0, time_updated = ? WHERE id = ?`,
			t, s.ms(), id); err != nil {
			return err
		}
		var err error
		if out, err = getSession(ctx, tx, id); err != nil {
			return err
		}
		*ev = append(*ev, pending{event.TypeSessionUpdated, map[string]any{"session": out}})
		return nil
	})
	if err != nil {
		return Session{}, err
	}
	return out, nil
}

// SetAutoTitle replaces the title with a generated one, only while the
// session's title is still automatic and equals expect (the title when the
// generation started). The title stays automatic-off afterwards, so it is
// generated at most once. It reports whether the title changed; a rename
// that happened meanwhile wins and yields false without an error.
func (s *Store) SetAutoTitle(ctx context.Context, id, expect, title string) (Session, bool, error) {
	t, err := ValidateTitle(title)
	if err != nil {
		return Session{}, false, err
	}
	var (
		out     Session
		changed bool
	)
	err = s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		res, err := tx.ExecContext(ctx, `UPDATE session SET title = ?, title_auto = 0, time_updated = ?
			WHERE id = ? AND title_auto = 1 AND title = ?`, t, s.ms(), id, expect)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if out, err = getSession(ctx, tx, id); err != nil {
			return err
		}
		if changed = n == 1; changed {
			*ev = append(*ev, pending{event.TypeSessionUpdated, map[string]any{"session": out}})
		}
		return nil
	})
	if err != nil {
		return Session{}, false, err
	}
	return out, changed, nil
}

// SetSessionModel stores the model a session uses from now on (a model
// switch). A nil or empty ref clears it, so the model is resolved per turn.
func (s *Store) SetSessionModel(ctx context.Context, id string, ref *ModelRef) (Session, error) {
	var prov, model any
	if ref != nil && ref.ProviderID != "" && ref.ModelID != "" {
		prov, model = ref.ProviderID, ref.ModelID
	}
	var out Session
	err := s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		if err := mustExist(ctx, tx, `SELECT 1 FROM session WHERE id = ?`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE session SET provider_id = ?, model_id = ?, time_updated = ? WHERE id = ?`,
			prov, model, s.ms(), id); err != nil {
			return err
		}
		var err error
		if out, err = getSession(ctx, tx, id); err != nil {
			return err
		}
		*ev = append(*ev, pending{event.TypeSessionUpdated, map[string]any{"session": out}})
		return nil
	})
	if err != nil {
		return Session{}, err
	}
	return out, nil
}

// SetSessionDirectory sets the working folder of a session, for example a
// git worktree; an empty dir switches it back to the project folder. It
// publishes session.updated.
func (s *Store) SetSessionDirectory(ctx context.Context, id, dir string) (Session, error) {
	var arg any
	if dir != "" {
		arg = dir
	}
	var out Session
	err := s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		if err := mustExist(ctx, tx, `SELECT 1 FROM session WHERE id = ?`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE session SET directory = ?, time_updated = ? WHERE id = ?`,
			arg, s.ms(), id); err != nil {
			return err
		}
		var err error
		if out, err = getSession(ctx, tx, id); err != nil {
			return err
		}
		*ev = append(*ev, pending{event.TypeSessionUpdated, map[string]any{"session": out}})
		return nil
	})
	if err != nil {
		return Session{}, err
	}
	return out, nil
}

var forkSuffix = regexp.MustCompile(`^(.+) \(fork #(\d+)\)$`)

// forkTitle returns "<title> (fork #1)" or increments an existing fork
// number, shortening the base so the result stays within MaxTitleLen.
func forkTitle(title string) string {
	base, n := title, 1
	if m := forkSuffix.FindStringSubmatch(title); m != nil {
		if k, err := strconv.Atoi(m[2]); err == nil {
			base, n = m[1], k+1
		}
	}
	suffix := " (fork #" + strconv.Itoa(n) + ")"
	if room := MaxTitleLen - utf8.RuneCountInString(suffix); utf8.RuneCountInString(base) > room {
		base = string([]rune(base)[:room])
	}
	return base + suffix
}

// ForkSession creates a new session in the same project with a new id and
// copies the settled history of the source into it: all messages (and their
// parts) before atMessageID, or every message when atMessageID is empty. User
// messages are always copied; assistant messages only when they have an
// outcome. Copied messages and parts get new ids. The source is unchanged and
// its staged revert is not copied.
func (s *Store) ForkSession(ctx context.Context, id, atMessageID string) (Session, error) {
	now := s.now()
	var out Session
	err := s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		src, err := getSession(ctx, tx, id)
		if err != nil {
			return err
		}
		bound := int64(1<<62 - 1)
		if atMessageID != "" {
			err := tx.QueryRowContext(ctx, `SELECT seq FROM message WHERE id = ? AND session_id = ?`,
				atMessageID, id).Scan(&bound)
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
		}
		msgs, err := loadMessages(ctx, tx, id, `AND seq < ? AND (role = 'user' OR outcome IS NOT NULL)`, bound)
		if err != nil {
			return err
		}
		parts, err := loadParts(ctx, tx, id)
		if err != nil {
			return err
		}

		newID_ := newID(PrefixSession, now)
		ms := now.UnixMilli()
		var prov, model any
		if src.Model != nil {
			prov, model = nullStr(src.Model.ProviderID), nullStr(src.Model.ModelID)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO session
			(id, project_id, forked_from, title, agent, provider_id, model_id, time_created, time_updated)
			VALUES (?,?,?,?,?,?,?,?,?)`,
			newID_, src.ProjectID, id, forkTitle(src.Title), src.Agent, prov, model, ms, ms); err != nil {
			return err
		}

		idMap := make(map[string]string, len(msgs))
		for _, m := range msgs {
			idMap[m.ID] = newID(PrefixMessage, now)
		}
		for _, m := range msgs {
			c := m
			c.ID, c.SessionID = idMap[m.ID], newID_
			if err := insertMessage(ctx, tx, c); err != nil {
				return err
			}
			for _, p := range parts[m.ID] {
				p.ID, p.MessageID, p.SessionID = newID(PrefixPart, now), c.ID, newID_
				if p.Type == PartCompaction {
					p.Data = remapThrough(p.Data, idMap)
				}
				if err := insertPart(ctx, tx, p); err != nil {
					return err
				}
			}
		}
		if out, err = getSession(ctx, tx, newID_); err != nil {
			return err
		}
		*ev = append(*ev, pending{event.TypeSessionCreated, map[string]any{"session": out}})
		return nil
	})
	if err != nil {
		return Session{}, err
	}
	return out, nil
}

// remapThrough rewrites a compaction part's through_message_id to the copied
// message id when that message was copied.
func remapThrough(data json.RawMessage, idMap map[string]string) json.RawMessage {
	var m map[string]json.RawMessage
	if json.Unmarshal(data, &m) != nil {
		return data
	}
	raw, ok := m["through_message_id"]
	if !ok {
		return data
	}
	var old string
	if json.Unmarshal(raw, &old) != nil {
		return data
	}
	nw, ok := idMap[old]
	if !ok {
		return data
	}
	m["through_message_id"], _ = json.Marshal(nw)
	b, err := json.Marshal(m)
	if err != nil {
		return data
	}
	return b
}

// RevertSession stages a revert of the session to a message of that session
// and updates the update time. Messages are kept; the staged marker is the
// Revert field of the session.
func (s *Store) RevertSession(ctx context.Context, id, toMessageID string) (Session, error) {
	if toMessageID == "" {
		return Session{}, fmt.Errorf("%w: message id is required", ErrInvalid)
	}
	var out Session
	err := s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		if err := mustExist(ctx, tx, `SELECT 1 FROM session WHERE id = ?`, id); err != nil {
			return err
		}
		if err := mustExist(ctx, tx, `SELECT 1 FROM message WHERE id = ? AND session_id = ?`, toMessageID, id); err != nil {
			return err
		}
		rv, err := json.Marshal(Revert{MessageID: toMessageID})
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE session SET revert = ?, time_updated = ? WHERE id = ?`,
			string(rv), s.ms(), id); err != nil {
			return err
		}
		if out, err = getSession(ctx, tx, id); err != nil {
			return err
		}
		*ev = append(*ev, pending{event.TypeSessionUpdated, map[string]any{"session": out}})
		return nil
	})
	if err != nil {
		return Session{}, err
	}
	return out, nil
}

// DeleteSession removes the session with its messages, parts and child
// (subagent) sessions. It publishes session.deleted for each removed session,
// descendants first.
func (s *Store) DeleteSession(ctx context.Context, id string) error {
	return s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		if err := mustExist(ctx, tx, `SELECT 1 FROM session WHERE id = ?`, id); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `WITH RECURSIVE d(id, depth) AS (
				SELECT id, 0 FROM session WHERE parent_id = ?
				UNION ALL
				SELECT s.id, d.depth + 1 FROM session s JOIN d ON s.parent_id = d.id)
			SELECT id FROM d ORDER BY depth DESC, id`, id)
		if err != nil {
			return err
		}
		var ids []string
		for rows.Next() {
			var c string
			if err := rows.Scan(&c); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, c)
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM session WHERE id = ?`, id); err != nil {
			return err
		}
		for _, c := range append(ids, id) {
			*ev = append(*ev, pending{event.TypeSessionDeleted, map[string]any{"session_id": c}})
		}
		return nil
	})
}

const messageCols = `id, session_id, seq, role, turn_id, agent, provider_id, model_id, outcome, error,
  tokens_input, tokens_output, finish_reason, time_created, time_completed, snapshot_start, snapshot_end, changed_files,
  synthetic, tokens_cache_read, tokens_cache_write, cost, tokens_reasoning, reasoning_effort, notice`

func scanMessage(r scanner) (Message, error) {
	var (
		m                                               Message
		turn, agent, prov, model, outcome, errj, finish sql.NullString
		tin, tout, done, cread, cwrite, treason         sql.NullInt64
		snapStart, snapEnd, changed                     sql.NullString
		effort, notice                                  sql.NullString
		cost                                            sql.NullFloat64
	)
	if err := r.Scan(&m.ID, &m.SessionID, &m.Seq, &m.Role, &turn, &agent, &prov, &model, &outcome, &errj,
		&tin, &tout, &finish, &m.TimeCreated, &done, &snapStart, &snapEnd, &changed, &m.Synthetic,
		&cread, &cwrite, &cost, &treason, &effort, &notice); err != nil {
		return Message{}, err
	}
	m.ReasoningEffort = effort.String
	if err := decodeJSONCol(notice, &m.Notice); err != nil {
		return Message{}, fmt.Errorf("decode notice: %w", err)
	}
	m.SnapshotStart, m.SnapshotEnd = snapStart.String, snapEnd.String
	if changed.Valid && changed.String != "" {
		if err := json.Unmarshal([]byte(changed.String), &m.ChangedFiles); err != nil {
			return Message{}, fmt.Errorf("decode changed files: %w", err)
		}
	}
	m.TurnID, m.Agent, m.ProviderID, m.ModelID = turn.String, agent.String, prov.String, model.String
	m.Outcome, m.FinishReason = outcome.String, finish.String
	if errj.Valid {
		m.Error = json.RawMessage(errj.String)
	}
	if tin.Valid {
		m.TokensInput = &tin.Int64
	}
	if tout.Valid {
		m.TokensOutput = &tout.Int64
	}
	if cread.Valid {
		m.TokensCacheRead = &cread.Int64
	}
	if cwrite.Valid {
		m.TokensCacheWrite = &cwrite.Int64
	}
	if treason.Valid {
		m.TokensReasoning = &treason.Int64
	}
	if cost.Valid {
		m.Cost = &cost.Float64
	}
	if done.Valid {
		m.TimeCompleted = &done.Int64
	}
	return m, nil
}

func loadMessages(ctx context.Context, q querier, sessionID, extra string, args ...any) ([]Message, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+messageCols+` FROM message WHERE session_id = ? `+extra+` ORDER BY seq`,
		append([]any{sessionID}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

const partCols = `id, message_id, session_id, ordinal, type, call_id, data, time_created, time_updated, secret`

func scanPart(r scanner) (Part, error) {
	var (
		p            Part
		call, secret sql.NullString
		data         string
	)
	if err := r.Scan(&p.ID, &p.MessageID, &p.SessionID, &p.Ordinal, &p.Type, &call, &data,
		&p.TimeCreated, &p.TimeUpdated, &secret); err != nil {
		return Part{}, err
	}
	if err := decodeJSONCol(secret, &p.Secret); err != nil {
		return Part{}, fmt.Errorf("decode part secret: %w", err)
	}
	p.CallID = call.String
	p.Data = json.RawMessage(data)
	return p, nil
}

// loadParts returns the parts of a session grouped by message id, each group
// in ordinal order.
func loadParts(ctx context.Context, q querier, sessionID string) (map[string][]Part, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+partCols+` FROM part WHERE session_id = ? ORDER BY message_id, ordinal`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]Part{}
	for rows.Next() {
		p, err := scanPart(rows)
		if err != nil {
			return nil, err
		}
		out[p.MessageID] = append(out[p.MessageID], p)
	}
	return out, rows.Err()
}

func insertMessage(ctx context.Context, q querier, m Message) error {
	var errj any
	if len(m.Error) > 0 {
		errj = string(m.Error)
	}
	var changed any
	if len(m.ChangedFiles) > 0 {
		b, err := json.Marshal(m.ChangedFiles)
		if err != nil {
			return err
		}
		changed = string(b)
	}
	notice, err := jsonArg(m.Notice)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, `INSERT INTO message (`+messageCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		m.ID, m.SessionID, m.Seq, m.Role, nullStr(m.TurnID), nullStr(m.Agent), nullStr(m.ProviderID),
		nullStr(m.ModelID), nullStr(m.Outcome), errj, m.TokensInput, m.TokensOutput, nullStr(m.FinishReason),
		m.TimeCreated, m.TimeCompleted, nullStr(m.SnapshotStart), nullStr(m.SnapshotEnd), changed, m.Synthetic,
		m.TokensCacheRead, m.TokensCacheWrite, m.Cost, m.TokensReasoning, nullStr(m.ReasoningEffort), notice)
	return err
}

func insertPart(ctx context.Context, q querier, p Part) error {
	secret, err := secretArg(p.Secret)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, `INSERT INTO part (`+partCols+`) VALUES (?,?,?,?,?,?,?,?,?,?)`,
		p.ID, p.MessageID, p.SessionID, p.Ordinal, p.Type, nullStr(p.CallID), string(p.Data),
		p.TimeCreated, p.TimeUpdated, secret)
	return err
}

// secretArg is the column value of a part secret: NULL for nil or empty.
func secretArg(sec *PartSecret) (any, error) {
	if sec == nil || *sec == (PartSecret{}) {
		return nil, nil
	}
	return jsonArg(sec)
}

// jsonArg is the JSON text of v, or NULL when v is a nil pointer.
func jsonArg[T any](v *T) (any, error) {
	if v == nil {
		return nil, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

// decodeJSONCol decodes a nullable JSON column into *dst; NULL or empty
// leaves *dst nil.
func decodeJSONCol[T any](col sql.NullString, dst **T) error {
	if !col.Valid || col.String == "" {
		return nil
	}
	v := new(T)
	if err := json.Unmarshal([]byte(col.String), v); err != nil {
		return err
	}
	*dst = v
	return nil
}

// LatestReasoningEffort returns the reasoning effort of the newest
// non-synthetic user message of the session that has one, or "" when none
// does.
func (s *Store) LatestReasoningEffort(ctx context.Context, sessionID string) (string, error) {
	var effort string
	err := s.db.QueryRowContext(ctx, `SELECT reasoning_effort FROM message
		WHERE session_id = ? AND role = 'user' AND synthetic = 0 AND reasoning_effort IS NOT NULL
		ORDER BY seq DESC LIMIT 1`, sessionID).Scan(&effort)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", wrapStorage(err)
	}
	return effort, nil
}

// AppendMessage stores m at the next sequence number of its session and bumps
// the session update time. m.ID must be set. A zero TimeCreated means now.
func (s *Store) AppendMessage(ctx context.Context, m Message) error {
	if err := validateMessage(m); err != nil {
		return err
	}
	return s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		return s.appendMessage(ctx, tx, &m, ev)
	})
}

func validateMessage(m Message) error {
	if m.ID == "" || m.SessionID == "" {
		return fmt.Errorf("%w: message id and session id are required", ErrInvalid)
	}
	if m.Role != RoleUser && m.Role != RoleAssistant {
		return fmt.Errorf("%w: unknown role %q", ErrInvalid, m.Role)
	}
	switch m.Outcome {
	case "", OutcomeCompleted, OutcomeAborted, OutcomeFailed:
	default:
		return fmt.Errorf("%w: unknown outcome %q", ErrInvalid, m.Outcome)
	}
	if len(m.Error) > 0 && !json.Valid(m.Error) {
		return fmt.Errorf("%w: error is not valid JSON", ErrInvalid)
	}
	return nil
}

// appendMessage is the body of AppendMessage inside tx; it sets m.Seq and
// a zero m.TimeCreated.
func (s *Store) appendMessage(ctx context.Context, tx *sql.Tx, m *Message, ev *[]pending) error {
	if err := mustExist(ctx, tx, `SELECT 1 FROM session WHERE id = ?`, m.SessionID); err != nil {
		return err
	}
	var seq int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq), 0) + 1 FROM message WHERE session_id = ?`,
		m.SessionID).Scan(&seq); err != nil {
		return err
	}
	m.Seq = seq
	if m.TimeCreated == 0 {
		m.TimeCreated = s.ms()
	}
	if err := insertMessage(ctx, tx, *m); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE session SET time_updated = ? WHERE id = ?`, s.ms(), m.SessionID); err != nil {
		return err
	}
	*ev = append(*ev, pending{event.TypeMessageUpdated, map[string]any{"message": *m}})
	return nil
}

// UpsertPart inserts the part, or updates type, call id, data, update time
// and secret of the existing part with the same id (keeping its ordinal and
// creation time, and the stored secret when p.Secret is nil). A new part gets the next free ordinal of its message. The message
// must exist; the part's SessionID is taken from the message.
func (s *Store) UpsertPart(ctx context.Context, p Part) error {
	if p.ID == "" || p.MessageID == "" {
		return fmt.Errorf("%w: part id and message id are required", ErrInvalid)
	}
	switch p.Type {
	case PartText, PartReasoning, PartTool, PartAttachment, PartCompaction, PartFinish, PartNotice:
	default:
		return fmt.Errorf("%w: unknown part type %q", ErrInvalid, p.Type)
	}
	if !json.Valid(p.Data) {
		return fmt.Errorf("%w: part data is not valid JSON", ErrInvalid)
	}
	return s.write(ctx, func(tx *sql.Tx, ev *[]pending) error {
		var sessionID string
		err := tx.QueryRowContext(ctx, `SELECT session_id FROM message WHERE id = ?`, p.MessageID).Scan(&sessionID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		now := s.ms()
		if p.TimeUpdated == 0 {
			p.TimeUpdated = now
		}
		var ord, created int64
		var owner string
		err = tx.QueryRowContext(ctx, `SELECT message_id, ordinal, time_created FROM part WHERE id = ?`, p.ID).
			Scan(&owner, &ord, &created)
		switch {
		case err == nil:
			if owner != p.MessageID {
				return fmt.Errorf("%w: part %s belongs to another message", ErrInvalid, p.ID)
			}
			p.Ordinal, p.TimeCreated, p.SessionID = ord, created, sessionID
			if p.Secret == nil {
				// Keep the stored secret: a commit before the signature
				// arrives must not clear it.
				if _, err := tx.ExecContext(ctx, `UPDATE part SET type = ?, call_id = ?, data = ?, time_updated = ? WHERE id = ?`,
					p.Type, nullStr(p.CallID), string(p.Data), p.TimeUpdated, p.ID); err != nil {
					return err
				}
				break
			}
			secret, err := secretArg(p.Secret)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE part SET type = ?, call_id = ?, data = ?, time_updated = ?, secret = ? WHERE id = ?`,
				p.Type, nullStr(p.CallID), string(p.Data), p.TimeUpdated, secret, p.ID); err != nil {
				return err
			}
		case errors.Is(err, sql.ErrNoRows):
			if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(ordinal), -1) + 1 FROM part WHERE message_id = ?`,
				p.MessageID).Scan(&p.Ordinal); err != nil {
				return err
			}
			if p.TimeCreated == 0 {
				p.TimeCreated = now
			}
			p.SessionID = sessionID
			if err := insertPart(ctx, tx, p); err != nil {
				return err
			}
		default:
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE session SET time_updated = ? WHERE id = ?`, now, sessionID); err != nil {
			return err
		}
		*ev = append(*ev, pending{event.TypeMessagePartUpdate, map[string]any{"part": p}})
		return nil
	})
}

// Messages returns the messages of a session in sequence order, each with its
// parts in ordinal order. It returns ErrNotFound for an unknown session and an
// empty (non-nil) slice for a session without messages.
func (s *Store) Messages(ctx context.Context, sessionID string) ([]MessageWithParts, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, wrapStorage(err)
	}
	defer tx.Rollback()
	if err := mustExist(ctx, tx, `SELECT 1 FROM session WHERE id = ?`, sessionID); err != nil {
		return nil, wrapStorage(err)
	}
	msgs, err := loadMessages(ctx, tx, sessionID, "")
	if err != nil {
		return nil, wrapStorage(err)
	}
	parts, err := loadParts(ctx, tx, sessionID)
	if err != nil {
		return nil, wrapStorage(err)
	}
	out := make([]MessageWithParts, 0, len(msgs))
	for _, m := range msgs {
		ps := parts[m.ID]
		if ps == nil {
			ps = []Part{}
		}
		out = append(out, MessageWithParts{Message: m, Parts: ps})
	}
	return out, nil
}
