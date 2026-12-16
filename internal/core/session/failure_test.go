package session

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/event"
)

// faults describes the failures the fault-injecting driver should produce.
type faults struct {
	mu         sync.Mutex
	failExec   string // fail statements containing this text
	failCommit bool
}

func (f *faults) set(exec string, commit bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failExec, f.failCommit = exec, commit
}

func (f *faults) execFails(q string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.failExec != "" && strings.Contains(q, f.failExec)
}

func (f *faults) commitFails() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.failCommit
}

var errInjected = errors.New("injected disk failure")

type faultConnector struct {
	inner driver.Driver
	dsn   string
	f     *faults
}

func (c *faultConnector) Connect(context.Context) (driver.Conn, error) {
	conn, err := c.inner.Open(c.dsn)
	if err != nil {
		return nil, err
	}
	return &faultConn{Conn: conn, f: c.f}, nil
}
func (c *faultConnector) Driver() driver.Driver { return c.inner }

type faultConn struct {
	driver.Conn
	f *faults
}

func (c *faultConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	bt, ok := c.Conn.(driver.ConnBeginTx)
	if !ok {
		return nil, errors.New("inner conn lacks BeginTx")
	}
	tx, err := bt.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &faultTx{Tx: tx, f: c.f}, nil
}

func (c *faultConn) PrepareContext(ctx context.Context, q string) (driver.Stmt, error) {
	if c.f.execFails(q) {
		return nil, errInjected
	}
	if p, ok := c.Conn.(driver.ConnPrepareContext); ok {
		return p.PrepareContext(ctx, q)
	}
	return c.Conn.Prepare(q)
}

func (c *faultConn) ExecContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	if c.f.execFails(q) {
		return nil, errInjected
	}
	e, ok := c.Conn.(driver.ExecerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	return e.ExecContext(ctx, q, args)
}

func (c *faultConn) QueryContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	qc, ok := c.Conn.(driver.QueryerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	return qc.QueryContext(ctx, q, args)
}

type faultTx struct {
	driver.Tx
	f *faults
}

func (t *faultTx) Commit() error {
	if t.f.commitFails() {
		_ = t.Tx.Rollback() // a failed COMMIT leaves nothing behind
		return errInjected
	}
	return t.Tx.Commit()
}

func faultDSN(path string) string {
	q := url.Values{}
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(FULL)")
	q.Add("_pragma", "foreign_keys(ON)")
	q.Add("_pragma", "busy_timeout(5000)")
	return "file:" + filepath.ToSlash(path) + "?" + q.Encode()
}

// faultyStore opens the database at path through the fault-injecting driver.
func faultyStore(t *testing.T, path string) (*Store, *event.Bus, *faults, *sql.DB) {
	t.Helper()
	ctx := context.Background()
	base, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	inner := base.Driver()
	if err := base.Close(); err != nil {
		t.Fatal(err)
	}
	f := &faults{}
	db := sql.OpenDB(&faultConnector{inner: inner, dsn: faultDSN(path), f: f})
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`INSERT OR IGNORE INTO project (id, root, name, time_created) VALUES ('prj_1','/a','a',1)`); err != nil {
		t.Fatal(err)
	}
	bus := event.New()
	return NewStore(db, bus), bus, f, db
}

func rowCount(t *testing.T, db *sql.DB, table string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM ` + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestFailedStatementRollsBackWithoutEvent(t *testing.T) {
	ctx := context.Background()
	s, bus, f, db := faultyStore(t, filepath.Join(t.TempDir(), "bellu.db"))
	ses, err := s.CreateSession(ctx, CreateSession{ProjectID: "prj_1"})
	if err != nil {
		t.Fatal(err)
	}
	baseline := len(bus.Snapshot())
	now := time.Now()

	// The message INSERT succeeds, then the session UPDATE fails: the whole
	// call must be rolled back, including the message row.
	f.set("UPDATE session SET time_updated", false)
	m := Message{ID: newID(PrefixMessage, now), SessionID: ses.ID, Role: RoleUser}
	if err := s.AppendMessage(ctx, m); !errors.Is(err, ErrStorage) {
		t.Fatalf("AppendMessage err = %v, want ErrStorage", err)
	}
	if n := rowCount(t, db, "message"); n != 0 {
		t.Fatalf("message rows after rollback = %d", n)
	}

	cases := map[string]func() error{
		"create": func() error { _, err := s.CreateSession(ctx, CreateSession{ProjectID: "prj_1"}); return err },
		"rename": func() error { _, err := s.RenameSession(ctx, ses.ID, "x"); return err },
		"fork":   func() error { _, err := s.ForkSession(ctx, ses.ID, ""); return err },
		"delete": func() error { return s.DeleteSession(ctx, ses.ID) },
	}
	stmts := map[string]string{
		"create": "INSERT INTO session",
		"rename": "UPDATE session SET title",
		"fork":   "INSERT INTO session",
		"delete": "DELETE FROM session",
	}
	for name, run := range cases {
		f.set(stmts[name], false)
		if err := run(); !errors.Is(err, ErrStorage) {
			t.Fatalf("%s err = %v, want ErrStorage", name, err)
		}
	}
	f.set("", false)
	if n := rowCount(t, db, "session"); n != 1 {
		t.Fatalf("sessions after failures = %d, want 1", n)
	}
	got, err := s.GetSession(ctx, ses.ID)
	if err != nil || got.Title != ses.Title {
		t.Fatalf("session changed by failed rename: %+v %v", got, err)
	}
	if n := len(bus.Snapshot()); n != baseline {
		t.Fatalf("events published by failed calls: %d", n-baseline)
	}
}

func TestFailedCommitPublishesNothingAndStoreStaysUsable(t *testing.T) {
	ctx := context.Background()
	s, bus, f, db := faultyStore(t, filepath.Join(t.TempDir(), "bellu.db"))

	f.set("", true)
	if _, err := s.CreateSession(ctx, CreateSession{ProjectID: "prj_1"}); !errors.Is(err, ErrStorage) {
		t.Fatalf("err = %v, want ErrStorage", err)
	}
	if n := rowCount(t, db, "session"); n != 0 {
		t.Fatalf("sessions = %d after failed commit", n)
	}
	if n := len(bus.Snapshot()); n != 0 {
		t.Fatalf("events = %d after failed commit", n)
	}

	// The store is usable again once the fault clears.
	f.set("", false)
	ses, err := s.CreateSession(ctx, CreateSession{ProjectID: "prj_1"})
	if err != nil {
		t.Fatalf("create after failure: %v", err)
	}
	m := Message{ID: newID(PrefixMessage, time.Now()), SessionID: ses.ID, Role: RoleUser}
	if err := s.AppendMessage(ctx, m); err != nil {
		t.Fatal(err)
	}

	// A failed part upsert at COMMIT leaves no part and no event.
	before := len(bus.Snapshot())
	f.set("", true)
	p := Part{ID: newID(PrefixPart, time.Now()), MessageID: m.ID, Type: PartText, Data: json.RawMessage(`{"text":"a"}`)}
	if err := s.UpsertPart(ctx, p); !errors.Is(err, ErrStorage) {
		t.Fatalf("UpsertPart err = %v, want ErrStorage", err)
	}
	f.set("", false)
	if n := rowCount(t, db, "part"); n != 0 {
		t.Fatalf("parts = %d after failed commit", n)
	}
	if n := len(bus.Snapshot()); n != before {
		t.Fatalf("events published by failed upsert")
	}
	if err := s.UpsertPart(ctx, p); err != nil {
		t.Fatalf("upsert after failure: %v", err)
	}
	if got := types(bus); got[len(got)-1] != event.TypeMessagePartUpdate {
		t.Fatalf("events = %v", got)
	}
}

func TestReopenReturnsLastCommittedData(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "bellu.db")
	s, _, f, db := faultyStore(t, path)

	ses, err := s.CreateSession(ctx, CreateSession{ProjectID: "prj_1"})
	if err != nil {
		t.Fatal(err)
	}
	m := Message{ID: newID(PrefixMessage, time.Now()), SessionID: ses.ID, Role: RoleAssistant, Outcome: OutcomeCompleted}
	if err := s.AppendMessage(ctx, m); err != nil {
		t.Fatal(err)
	}
	p := Part{ID: newID(PrefixPart, time.Now()), MessageID: m.ID, Type: PartText, Data: json.RawMessage(`{"text":"committed"}`)}
	if err := s.UpsertPart(ctx, p); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RenameSession(ctx, ses.ID, "kept"); err != nil {
		t.Fatal(err)
	}

	// Failed writes after the last commit must not show up after restart.
	f.set("", true)
	if _, err := s.RenameSession(ctx, ses.ID, "lost"); !errors.Is(err, ErrStorage) {
		t.Fatalf("err = %v", err)
	}
	p2 := p
	p2.Data = json.RawMessage(`{"text":"lost"}`)
	if err := s.UpsertPart(ctx, p2); !errors.Is(err, ErrStorage) {
		t.Fatalf("err = %v", err)
	}
	f.set("", false)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db2, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer db2.Close()
	s2 := NewStore(db2, nil)

	got, err := s2.GetSession(ctx, ses.ID)
	if err != nil || got.Title != "kept" {
		t.Fatalf("session after reopen: %+v %v", got, err)
	}
	msgs, err := s2.Messages(ctx, ses.ID)
	if err != nil || len(msgs) != 1 || msgs[0].Message.ID != m.ID || len(msgs[0].Parts) != 1 {
		t.Fatalf("messages after reopen: %+v %v", msgs, err)
	}
	if string(msgs[0].Parts[0].Data) != `{"text":"committed"}` {
		t.Fatalf("part data = %s", msgs[0].Parts[0].Data)
	}
	list, err := s2.ListSessions(ctx, "prj_1")
	if err != nil || len(list) != 1 {
		t.Fatalf("list after reopen: %v %v", list, err)
	}
	// The reopened store accepts new writes.
	if _, err := s2.CreateSession(ctx, CreateSession{ProjectID: "prj_1"}); err != nil {
		t.Fatalf("create after reopen: %v", err)
	}
}

func TestOpenCreatesDatabaseFileAndReopenKeepsSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bellu.db")
	db, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	db, err = Open(context.Background(), path)
	if err != nil {
		t.Fatalf("second open: %v", err)
	}
	defer db.Close()
	if v, err := schemaVersion(context.Background(), db); err != nil || v < 1 {
		t.Fatalf("schema version = %d, %v", v, err)
	}
}
