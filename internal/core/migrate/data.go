package migrate

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/dhana0123/bellu-code/internal/core/credential"
	"github.com/dhana0123/bellu-code/internal/core/migrate/legacynames"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// DatabaseFileName is the Bellu session database inside the Bellu data folder.
const DatabaseFileName = "bellu.db"

// DataOutcome describes the result of importing the old fork data.
type DataOutcome struct {
	Outcome
	Sessions       int // sessions copied
	Messages       int // messages copied
	Parts          int // parts copied
	SkippedMessage int // messages of a kind Bellu does not store (system, shell, ...)
	Credentials    int // provider credentials written
}

// MigrateGlobalData copies the sessions, messages, parts and credentials of
// the old fork from <dataHome>/<old data folder> into <dataHome>/bellu
// (bellu.db and credentials.json). Session, message and project ids, titles
// and message order are kept. The old database is opened read-only. Sessions
// that already exist in bellu.db and providers that already have a credential
// are left unchanged. On any error nothing is kept: bellu.db is removed if
// this call created it (otherwise its transaction rolls back) and
// credentials.json is restored.
func MigrateGlobalData(ctx context.Context, dataHome string, o Options) DataOutcome {
	log := o.logger()
	legacyDB := filepath.Join(dataHome, legacynames.GlobalDataDirName, legacynames.LegacyDatabaseName)
	targetDir := filepath.Join(dataHome, legacynames.BelluGlobalDirName)
	out := DataOutcome{Outcome: Outcome{Target: targetDir}}
	marker := markerPath(o.StateDir, filepath.Join(targetDir, DatabaseFileName))
	if _, err := os.Stat(marker); err == nil {
		out.Status = StatusAlreadyDone
		return out
	}
	if st, err := os.Stat(legacyDB); err != nil || st.IsDir() {
		out.Status = StatusNoLegacy
		return out
	}
	if err := importData(ctx, legacyDB, targetDir, &out); err != nil {
		var fe *fileError
		file := legacyDB
		if errors.As(err, &fe) {
			file = fe.Path
		}
		log.Error("session migration failed; continuing without old sessions", "file", file, "error", err)
		out.Status, out.Err = StatusFailed, err
		out.Sessions, out.Messages, out.Parts, out.Credentials = 0, 0, 0, 0
		return out
	}
	if err := writeMarker(marker); err != nil {
		log.Error("session migration: cannot write done-marker", "file", marker, "error", err)
	}
	log.Info("sessions migrated", "sessions", out.Sessions, "messages", out.Messages,
		"credentials", out.Credentials, "target", targetDir)
	out.Status = StatusMigrated
	return out
}

func openLegacy(path string) (*sql.DB, error) {
	q := url.Values{}
	q.Set("mode", "ro")
	q.Add("_pragma", "query_only(1)")
	q.Add("_pragma", "busy_timeout(5000)")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func hasTable(ctx context.Context, db *sql.DB, name string) bool {
	var n int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, name).Scan(&n)
	return err == nil && n > 0
}

func importData(ctx context.Context, legacyPath, targetDir string, out *DataOutcome) (err error) {
	src, err := openLegacy(legacyPath)
	if err != nil {
		return &fileError{Path: legacyPath, Err: err}
	}
	defer src.Close()

	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return &fileError{Path: targetDir, Err: err}
	}
	dbPath := filepath.Join(targetDir, DatabaseFileName)
	_, statErr := os.Stat(dbPath)
	created := statErr != nil

	store := credential.Open(targetDir)
	prevCreds, credErr := os.ReadFile(store.Path())
	hadCreds := credErr == nil
	credsTouched := false

	var dst *sql.DB
	defer func() {
		if err == nil {
			return
		}
		if dst != nil {
			dst.Close()
		}
		if credsTouched {
			if hadCreds {
				_ = os.WriteFile(store.Path(), prevCreds, 0o600)
			} else {
				_ = os.Remove(store.Path())
			}
		}
		if created {
			for _, suffix := range []string{"", "-wal", "-shm"} {
				_ = os.Remove(dbPath + suffix)
			}
		}
	}()

	dst, err = session.Open(ctx, dbPath)
	if err != nil {
		return &fileError{Path: dbPath, Err: err}
	}
	tx, err := dst.BeginTx(ctx, nil)
	if err != nil {
		return &fileError{Path: dbPath, Err: err}
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	if _, err = tx.ExecContext(ctx, `PRAGMA defer_foreign_keys = ON`); err != nil {
		return &fileError{Path: dbPath, Err: err}
	}

	if hasTable(ctx, src, "session_v2") {
		if err = importSessions(ctx, src, tx, out); err != nil {
			return &fileError{Path: legacyPath, Err: err}
		}
	}
	if hasTable(ctx, src, "credential") {
		credsTouched = true
		if out.Credentials, err = importCredentials(ctx, src, store); err != nil {
			return &fileError{Path: store.Path(), Err: err}
		}
	}
	if err = tx.Commit(); err != nil {
		return &fileError{Path: dbPath, Err: err}
	}
	if err = dst.Close(); err != nil {
		return &fileError{Path: dbPath, Err: err}
	}
	dst = nil
	return nil
}

type legacySession struct {
	id, projectID, parentID, forkedFrom string
	slug, title, agent, model           sql.NullString
	cost                                float64
	tokIn, tokOut, created, updated     int64
}

func importSessions(ctx context.Context, src *sql.DB, tx *sql.Tx, out *DataOutcome) error {
	projects, err := loadProjects(ctx, src)
	if err != nil {
		return err
	}
	rows, err := src.QueryContext(ctx, `SELECT id, project_id, COALESCE(parent_id,''), COALESCE(fork_session_id,''),
		slug, title, agent, model, COALESCE(cost,0), COALESCE(tokens_input,0), COALESCE(tokens_output,0),
		time_created, time_updated FROM session_v2 ORDER BY time_created, id`)
	if err != nil {
		return err
	}
	var sessions []legacySession
	known := map[string]bool{}
	for rows.Next() {
		var s legacySession
		if err := rows.Scan(&s.id, &s.projectID, &s.parentID, &s.forkedFrom, &s.slug, &s.title, &s.agent, &s.model,
			&s.cost, &s.tokIn, &s.tokOut, &s.created, &s.updated); err != nil {
			rows.Close()
			return err
		}
		sessions = append(sessions, s)
		known[s.id] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()

	hasMessages := hasTable(ctx, src, "session_message")
	hasParts := hasTable(ctx, src, "session_part")
	projectIDs := map[string]string{}
	for _, s := range sessions {
		p, ok := projects[s.projectID]
		if !ok {
			continue // project row missing: nothing to attach the session to
		}
		pid, ok := projectIDs[s.projectID]
		if !ok {
			if pid, err = ensureProject(ctx, tx, s.projectID, p); err != nil {
				return err
			}
			projectIDs[s.projectID] = pid
		}
		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM session WHERE id = ?`, s.id).Scan(&exists); err != nil {
			return err
		}
		if exists > 0 {
			continue
		}
		parent := s.parentID
		if !known[parent] {
			parent = ""
		}
		var prov, model any
		if s.model.Valid {
			var m struct {
				ID         string `json:"id"`
				ProviderID string `json:"providerID"`
			}
			if json.Unmarshal([]byte(s.model.String), &m) == nil && m.ID != "" {
				prov, model = nullIfEmpty(m.ProviderID), m.ID
			}
		}
		agent := s.agent.String
		if agent == "" {
			agent = session.DefaultAgent
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO session
			(id, project_id, parent_id, forked_from, title, agent, provider_id, model_id,
			 tokens_input, tokens_output, cost, time_created, time_updated)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			s.id, pid, nullIfEmpty(parent), nullIfEmpty(s.forkedFrom), importTitle(s), agent, prov, model,
			s.tokIn, s.tokOut, s.cost, s.created, s.updated); err != nil {
			return err
		}
		out.Sessions++
		if hasMessages {
			if err := importMessages(ctx, src, tx, s.id, hasParts, out); err != nil {
				return err
			}
		}
	}
	return nil
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// importTitle returns a title that satisfies the 1-256 character rule.
func importTitle(s legacySession) string {
	t := strings.TrimSpace(s.title.String)
	if t == "" {
		t = strings.TrimSpace(s.slug.String)
	}
	if t == "" {
		t = s.id
	}
	if utf8.RuneCountInString(t) > session.MaxTitleLen {
		t = string([]rune(t)[:session.MaxTitleLen])
	}
	return t
}

type legacyProject struct {
	worktree, name string
	created        int64
}

func loadProjects(ctx context.Context, src *sql.DB) (map[string]legacyProject, error) {
	out := map[string]legacyProject{}
	if !hasTable(ctx, src, "project") {
		return out, nil
	}
	rows, err := src.QueryContext(ctx, `SELECT id, worktree, name, time_created FROM project`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, wt string
		var name sql.NullString
		var created int64
		if err := rows.Scan(&id, &wt, &name, &created); err != nil {
			return nil, err
		}
		out[id] = legacyProject{worktree: wt, name: name.String, created: created}
	}
	return out, rows.Err()
}

// ensureProject returns the id of the Bellu project for the legacy project,
// matching by id, then by root, and inserting it otherwise.
func ensureProject(ctx context.Context, tx *sql.Tx, id string, p legacyProject) (string, error) {
	var got string
	err := tx.QueryRowContext(ctx, `SELECT id FROM project WHERE id = ? OR root = ? ORDER BY id = ? DESC`,
		id, p.worktree, id).Scan(&got)
	if err == nil {
		return got, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	name := p.name
	if name == "" {
		name = filepath.Base(p.worktree)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO project (id, root, name, time_created) VALUES (?,?,?,?)`,
		id, p.worktree, name, p.created)
	return id, err
}

type legacyMessage struct {
	id, typ string
	created int64
	data    json.RawMessage
	parts   []legacyPart
	seq     int64
}

type legacyPart struct {
	typ, callID     string
	created, update int64
	data            json.RawMessage
}

func importMessages(ctx context.Context, src *sql.DB, tx *sql.Tx, sessionID string, hasParts bool, out *DataOutcome) error {
	rows, err := src.QueryContext(ctx, `SELECT id, type, seq, time_created, data FROM session_message
		WHERE session_id = ? ORDER BY seq, id`, sessionID)
	if err != nil {
		return err
	}
	var msgs []*legacyMessage
	byID := map[string]*legacyMessage{}
	for rows.Next() {
		m := &legacyMessage{}
		var data string
		if err := rows.Scan(&m.id, &m.typ, &m.seq, &m.created, &data); err != nil {
			rows.Close()
			return err
		}
		m.data = json.RawMessage(data)
		msgs = append(msgs, m)
		byID[m.id] = m
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()

	if hasParts {
		prows, err := src.QueryContext(ctx, `SELECT message_id, type, COALESCE(call_id,''), time_created, time_updated, data
			FROM session_part WHERE session_id = ? ORDER BY message_id, ordinal`, sessionID)
		if err != nil {
			return err
		}
		for prows.Next() {
			var mid, data string
			var p legacyPart
			if err := prows.Scan(&mid, &p.typ, &p.callID, &p.created, &p.update, &data); err != nil {
				prows.Close()
				return err
			}
			p.data = json.RawMessage(data)
			if m := byID[mid]; m != nil {
				m.parts = append(m.parts, p)
			}
		}
		if err := prows.Err(); err != nil {
			return err
		}
		prows.Close()
	}

	var seq int64
	for _, m := range msgs {
		if m.typ != "user" && m.typ != "assistant" {
			out.SkippedMessage++
			continue
		}
		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM message WHERE id = ?`, m.id).Scan(&exists); err != nil {
			return err
		}
		if exists > 0 {
			out.SkippedMessage++
			continue
		}
		seq++
		parts, err := insertLegacyMessage(ctx, tx, sessionID, seq, m)
		if err != nil {
			return err
		}
		out.Messages++
		out.Parts += parts
	}
	return nil
}

type legacyMessageData struct {
	Text  string `json:"text"`
	Agent string `json:"agent"`
	Model struct {
		ID         string `json:"id"`
		ProviderID string `json:"providerID"`
	} `json:"model"`
	Content []json.RawMessage `json:"content"`
	Finish  string            `json:"finish"`
	Error   json.RawMessage   `json:"error"`
	Tokens  *struct {
		Input  float64 `json:"input"`
		Output float64 `json:"output"`
	} `json:"tokens"`
	Time struct {
		Completed *int64 `json:"completed"`
	} `json:"time"`
}

func insertLegacyMessage(ctx context.Context, tx *sql.Tx, sessionID string, seq int64, m *legacyMessage) (int, error) {
	var d legacyMessageData
	_ = json.Unmarshal(m.data, &d) // an unreadable body keeps the message with no text

	role := session.RoleUser
	var outcome, finish any
	var errJSON, prov, model, agent, tokIn, tokOut, completed any
	if m.typ == "assistant" {
		role = session.RoleAssistant
		agent, finish = nullIfEmpty(d.Agent), nullIfEmpty(d.Finish)
		if d.Model.ID != "" {
			prov, model = nullIfEmpty(d.Model.ProviderID), d.Model.ID
		}
		if len(d.Error) > 0 && string(d.Error) != "null" {
			errJSON, outcome = string(d.Error), session.OutcomeFailed
		} else if d.Time.Completed != nil {
			outcome = session.OutcomeCompleted
		} else {
			outcome = session.OutcomeAborted
		}
		if d.Time.Completed != nil {
			completed = *d.Time.Completed
		}
		if d.Tokens != nil {
			tokIn, tokOut = int64(d.Tokens.Input), int64(d.Tokens.Output)
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO message
		(id, session_id, seq, role, agent, provider_id, model_id, outcome, error, tokens_input, tokens_output,
		 finish_reason, time_created, time_completed)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		m.id, sessionID, seq, role, agent, prov, model, outcome, errJSON, tokIn, tokOut, finish,
		m.created, completed); err != nil {
		return 0, err
	}

	var parts []session.Part
	if role == session.RoleUser {
		if d.Text != "" {
			parts = append(parts, textPart(m, d.Text))
		}
	} else {
		if len(m.parts) == 0 {
			for _, c := range d.Content {
				m.parts = append(m.parts, legacyPart{data: c, created: m.created, update: m.created})
			}
		}
		for _, lp := range m.parts {
			if p, ok := convertPart(m, lp); ok {
				parts = append(parts, p)
			}
		}
	}
	for i, p := range parts {
		if _, err := tx.ExecContext(ctx, `INSERT INTO part
			(id, message_id, session_id, ordinal, type, call_id, data, time_created, time_updated)
			VALUES (?,?,?,?,?,?,?,?,?)`,
			session.NewPartID(), m.id, sessionID, i, p.Type, nullIfEmpty(p.CallID), string(p.Data),
			p.TimeCreated, p.TimeUpdated); err != nil {
			return 0, err
		}
	}
	return len(parts), nil
}

func textPart(m *legacyMessage, text string) session.Part {
	b, _ := json.Marshal(map[string]string{"text": text})
	return session.Part{Type: session.PartText, Data: b, TimeCreated: m.created, TimeUpdated: m.created}
}

type legacyContent struct {
	Type  string `json:"type"`
	Text  string `json:"text"`
	ID    string `json:"id"`
	Name  string `json:"name"`
	State struct {
		Status  string          `json:"status"`
		Input   json.RawMessage `json:"input"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	} `json:"state"`
	Time struct {
		Ran       *int64 `json:"ran"`
		Completed *int64 `json:"completed"`
	} `json:"time"`
}

func convertPart(m *legacyMessage, lp legacyPart) (session.Part, bool) {
	var c legacyContent
	if json.Unmarshal(lp.data, &c) != nil {
		return session.Part{}, false
	}
	typ := c.Type
	if typ == "" {
		typ = lp.typ
	}
	p := session.Part{TimeCreated: lp.created, TimeUpdated: lp.update}
	switch typ {
	case "text", "reasoning":
		if c.Text == "" {
			return session.Part{}, false
		}
		p.Type = typ
		p.Data, _ = json.Marshal(map[string]string{"text": c.Text})
	case "tool":
		p.Type = session.PartTool
		p.CallID = lp.callID
		if p.CallID == "" {
			p.CallID = c.ID
		}
		input := c.State.Input
		if len(input) == 0 {
			input = json.RawMessage("{}")
		}
		data := map[string]any{"tool": c.Name, "input": input}
		var output []string
		for _, ct := range c.State.Content {
			if ct.Type == "text" {
				output = append(output, ct.Text)
			}
		}
		switch c.State.Status {
		case "completed":
			data["status"] = "completed"
			if len(output) > 0 {
				data["output"] = strings.Join(output, "\n")
			}
		case "error":
			data["status"] = "error"
			data["error"] = c.State.Error.Message
		default: // streaming or running when the old server stopped
			data["status"] = "error"
			data["error"] = "interrupted"
		}
		if c.Time.Ran != nil {
			data["time_start"] = *c.Time.Ran
		}
		if c.Time.Completed != nil {
			data["time_end"] = *c.Time.Completed
		}
		p.Data, _ = json.Marshal(data)
	default:
		return session.Part{}, false
	}
	return p, true
}

// importCredentials writes the old credentials into the credential store, one
// per integration (the active one, else the newest). A provider that already
// has a credential keeps it. It returns the number written.
func importCredentials(ctx context.Context, src *sql.DB, store *credential.Store) (int, error) {
	rows, err := src.QueryContext(ctx, `SELECT integration_id, value FROM credential
		WHERE integration_id IS NOT NULL AND integration_id <> ''
		ORDER BY COALESCE(active,0) DESC, time_created DESC, id`)
	if err != nil {
		return 0, err
	}
	type item struct {
		provider string
		cred     credential.Credential
	}
	var items []item
	seen := map[string]bool{}
	for rows.Next() {
		var id, value string
		if err := rows.Scan(&id, &value); err != nil {
			rows.Close()
			return 0, err
		}
		if seen[id] {
			continue
		}
		c, ok := convertCredential(value)
		if !ok {
			continue
		}
		seen[id] = true
		items = append(items, item{id, c})
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	rows.Close()

	n := 0
	for _, it := range items {
		if _, exists, err := store.Get(it.provider); err != nil {
			return n, err
		} else if exists {
			continue
		}
		if err := store.Set(it.provider, it.cred); err != nil {
			return n, fmt.Errorf("write credential for %q: %w", it.provider, err)
		}
		n++
	}
	return n, nil
}

// convertCredential maps a legacy credential value. External references carry
// no secret and are not imported.
func convertCredential(value string) (credential.Credential, bool) {
	var v struct {
		Type     string         `json:"type"`
		Key      string         `json:"key"`
		Access   string         `json:"access"`
		Refresh  string         `json:"refresh"`
		Expires  float64        `json:"expires"`
		Metadata map[string]any `json:"metadata"`
	}
	if json.Unmarshal([]byte(value), &v) != nil {
		return credential.Credential{}, false
	}
	var meta map[string]string
	if len(v.Metadata) > 0 {
		meta = make(map[string]string, len(v.Metadata))
		for k, mv := range v.Metadata {
			if s, ok := mv.(string); ok {
				meta[k] = s
			} else if b, err := json.Marshal(mv); err == nil {
				meta[k] = string(b)
			}
		}
	}
	switch v.Type {
	case "key":
		if v.Key == "" {
			return credential.Credential{}, false
		}
		return credential.Credential{Type: credential.TypeKey, Key: credential.Secret(v.Key), Metadata: meta}, true
	case "oauth":
		if v.Access == "" && v.Refresh == "" {
			return credential.Credential{}, false
		}
		return credential.Credential{Type: credential.TypeOAuth, Access: credential.Secret(v.Access),
			Refresh: credential.Secret(v.Refresh), Expires: int64(v.Expires), Metadata: meta}, true
	}
	return credential.Credential{}, false
}
