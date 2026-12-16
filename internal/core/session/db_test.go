package session

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOpenPragmasAndSchema(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "bellu.db")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var mode string
	db.QueryRow(`PRAGMA journal_mode`).Scan(&mode)
	if mode != "wal" {
		t.Errorf("journal_mode = %q", mode)
	}
	var sync, fk int
	db.QueryRow(`PRAGMA synchronous`).Scan(&sync)
	db.QueryRow(`PRAGMA foreign_keys`).Scan(&fk)
	if sync != 2 || fk != 1 {
		t.Errorf("synchronous=%d foreign_keys=%d", sync, fk)
	}
	for _, tbl := range []string{"project", "session", "message", "part", "schema_version"} {
		var n int
		db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name=?`, tbl).Scan(&n)
		if n != 1 {
			t.Errorf("table %s missing", tbl)
		}
	}
	if v, _ := schemaVersion(ctx, db); v != 1 {
		t.Errorf("version = %d", v)
	}
	// Re-running is a no-op.
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if v, _ := schemaVersion(ctx, db); v != 1 {
		t.Errorf("version after rerun = %d", v)
	}
}

func TestForeignKeyCascadeAndTitleCheck(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "bellu.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.Exec(`INSERT INTO project VALUES ('prj_1','/r','r',1)`)
	if _, err := db.Exec(`INSERT INTO session (id,project_id,title,agent,time_created,time_updated) VALUES ('s','prj_1','','a',1,1)`); err == nil {
		t.Error("empty title accepted")
	}
	if _, err := db.Exec(`INSERT INTO session (id,project_id,title,agent,time_created,time_updated) VALUES ('s','nope','t','a',1,1)`); err == nil {
		t.Error("foreign key not enforced")
	}
	db.Exec(`INSERT INTO session (id,project_id,title,agent,time_created,time_updated) VALUES ('s','prj_1','t','a',1,1)`)
	db.Exec(`DELETE FROM project WHERE id='prj_1'`)
	var n int
	db.QueryRow(`SELECT count(*) FROM session`).Scan(&n)
	if n != 0 {
		t.Error("cascade did not delete session")
	}
}

func TestIDs(t *testing.T) {
	a := newID(PrefixSession, time.UnixMilli(1_700_000_000_000))
	b := newID(PrefixSession, time.UnixMilli(1_700_000_000_001))
	if !strings.HasPrefix(a, "ses_") || len(a) != 4+26 {
		t.Fatalf("bad id %q", a)
	}
	if !(a < b) {
		t.Errorf("not sortable: %s %s", a, b)
	}
	if NewMessageID()[:4] != "msg_" || NewPartID()[:4] != "prt_" {
		t.Error("prefixes")
	}
	if NewSessionID() == NewSessionID() {
		t.Error("ids collide")
	}
}

func TestDefaultTitle(t *testing.T) {
	got := DefaultTitle(time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC))
	if got != "New session – 2025-01-02T03:04:05Z" {
		t.Errorf("got %q", got)
	}
}
